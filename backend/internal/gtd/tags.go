package gtd

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Errors of tags and properties.
var (
	ErrBadTag      = errors.New("a tag is letters, digits, '_' and '-'")
	ErrBadProperty = errors.New("a property needs a key, and keys must differ")
)

// Property is the user's own "key: value" on an item.
type Property struct {
	Key   string
	Value string
}

var (
	tagPattern = regexp.MustCompile(`^[\p{L}\p{N}_-]+$`)
	// A hashtag starts a word and a letter follows '#', so "page#top" and "#1" are not tags.
	hashtagPattern = regexp.MustCompile(`(?:^|\s)#(\p{L}[\p{L}\p{N}_-]*)`)
)

// normalizeTags lowercases the tags, drops a leading '#' and repeats, and sorts them.
func normalizeTags(tags []string) ([]string, error) {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))
		if !tagPattern.MatchString(t) {
			return nil, fmt.Errorf("%w: %q", ErrBadTag, t)
		}
		out = append(out, t)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// hashtags are the tags written in text as #tag.
func hashtags(text string) []string {
	var tags []string
	for _, m := range hashtagPattern.FindAllStringSubmatch(text, -1) {
		tags = append(tags, strings.ToLower(m[1]))
	}
	return tags
}

// tagFromText adds the hashtags of text to the item's tags.
func tagFromText(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, text string) error {
	tags := hashtags(text)
	if len(tags) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO item_tags (item_id, tag) SELECT $1, unnest($2::text[]) ON CONFLICT DO NOTHING`, itemID, tags,
	); err != nil {
		return fmt.Errorf("tag from text: %w", err)
	}
	return nil
}

// ownItem locks one of the user's items; ErrNotFound if there is none.
func ownItem(ctx context.Context, tx pgx.Tx, userID, itemID uuid.UUID) error {
	var found bool
	err := tx.QueryRow(ctx,
		`SELECT true FROM items WHERE id = $1 AND user_id = $2 FOR UPDATE`, itemID, userID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// SetTags replaces the tags of one of the user's items and returns them as stored.
func (s *Service) SetTags(ctx context.Context, userID, itemID uuid.UUID, tags []string) ([]string, error) {
	tags, err := normalizeTags(tags)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := ownItem(ctx, tx, userID, itemID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_tags WHERE item_id = $1`, itemID); err != nil {
			return fmt.Errorf("clear tags: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO item_tags (item_id, tag) SELECT $1, unnest($2::text[])`, itemID, tags,
		); err != nil {
			return fmt.Errorf("set tags: %w", err)
		}
		return nil
	})
	return tags, err
}

// SetProperties replaces the properties of one of the user's items and returns them as stored.
func (s *Service) SetProperties(ctx context.Context, userID, itemID uuid.UUID, props []Property) ([]Property, error) {
	keys := make([]string, 0, len(props))
	values := make([]string, 0, len(props))
	for _, p := range props {
		key := strings.TrimSpace(p.Key)
		if key == "" || slices.Contains(keys, key) {
			return nil, fmt.Errorf("%w: %q", ErrBadProperty, key)
		}
		keys = append(keys, key)
		values = append(values, strings.TrimSpace(p.Value))
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := ownItem(ctx, tx, userID, itemID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_properties WHERE item_id = $1`, itemID); err != nil {
			return fmt.Errorf("clear properties: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO item_properties (item_id, key, value) SELECT $1, unnest($2::text[]), unnest($3::text[])`,
			itemID, keys, values,
		); err != nil {
			return fmt.Errorf("set properties: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ItemProperties(ctx, userID, itemID)
}

// ItemTags returns the tags of one of the user's items, sorted.
func (s *Service) ItemTags(ctx context.Context, userID, itemID uuid.UUID) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.tag FROM item_tags t JOIN items i ON i.id = t.item_id
		WHERE t.item_id = $1 AND i.user_id = $2 ORDER BY t.tag`, itemID, userID)
	if err != nil {
		return nil, fmt.Errorf("item tags: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ItemProperties returns the properties of one of the user's items, sorted by key.
func (s *Service) ItemProperties(ctx context.Context, userID, itemID uuid.UUID) ([]Property, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.key, p.value FROM item_properties p JOIN items i ON i.id = p.item_id
		WHERE p.item_id = $1 AND i.user_id = $2 ORDER BY p.key`, itemID, userID)
	if err != nil {
		return nil, fmt.Errorf("item properties: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Property])
}

// TagNames returns every tag the user has put on an item, sorted.
func (s *Service) TagNames(ctx context.Context, userID uuid.UUID) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT t.tag FROM item_tags t JOIN items i ON i.id = t.item_id
		WHERE i.user_id = $1 ORDER BY t.tag`, userID)
	if err != nil {
		return nil, fmt.Errorf("tag names: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// PropertyValues returns each property key the user has used with its distinct values.
func (s *Service) PropertyValues(ctx context.Context, userID uuid.UUID) (map[string][]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT p.key, p.value FROM item_properties p JOIN items i ON i.id = p.item_id
		WHERE i.user_id = $1 ORDER BY p.key, p.value`, userID)
	if err != nil {
		return nil, fmt.Errorf("property values: %w", err)
	}
	props, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Property])
	if err != nil {
		return nil, fmt.Errorf("property values: %w", err)
	}
	values := make(map[string][]string)
	for _, p := range props {
		values[p.Key] = append(values[p.Key], p.Value)
	}
	return values, nil
}
