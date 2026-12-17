package gtd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Kinds of media an item can hold.
const (
	MediaPhoto = "photo"
	MediaVideo = "video"
)

// Media is a photo or video kept in Telegram: Belka stores only its file_id.
type Media struct {
	Kind        string // MediaPhoto or MediaVideo
	FileID      string
	ThumbFileID string // a video's thumbnail, if Telegram made one
}

// Forward is where a forwarded message came from; zero for the user's own message.
type Forward struct {
	From string // the author, chat or channel
	URL  string // the original post, for a public channel
}

// Message is a Telegram message to capture: a forwarded text, or a photo or video
// with its caption. The messages of an album share MediaGroupID and become one item.
type Message struct {
	Content      string
	Media        *Media
	MessageID    int
	MediaGroupID string
	Forward      Forward
}

// CaptureMessage puts a message into the user's Inbox. An album message joins the item
// of its album; created is false then. Media without a caption makes an item without
// content, which is not offered for clarifying until Caption gives it one.
func (s *Service) CaptureMessage(ctx context.Context, userID uuid.UUID, m Message) (uuid.UUID, bool, error) {
	content := strings.TrimSpace(m.Content)
	if content == "" && m.Media == nil {
		return uuid.Nil, false, ErrEmptyContent
	}
	source := "text"
	if m.Media != nil {
		source = "media"
	}
	var (
		id      uuid.UUID
		created bool
	)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		newID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		// Album messages arrive in parallel: the unique album ID merges them, and the
		// caption may come with any of them.
		if err := tx.QueryRow(ctx, `
			INSERT INTO items (id, user_id, list, content, source, forward_from, forward_url, media_group_id)
			VALUES ($1, $2, 'inbox', $3, $4, nullif($5, ''), nullif($6, ''), nullif($7, ''))
			ON CONFLICT (user_id, media_group_id) WHERE media_group_id IS NOT NULL
			DO UPDATE SET content = CASE WHEN items.content = '' THEN excluded.content ELSE items.content END,
			              updated_at = now()
			RETURNING id, xmax = 0`,
			newID, userID, content, source, m.Forward.From, m.Forward.URL, m.MediaGroupID,
		).Scan(&id, &created); err != nil {
			return fmt.Errorf("insert item: %w", err)
		}
		if err := tagFromText(ctx, tx, id, content); err != nil {
			return err
		}
		if m.Media == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO item_media (item_id, user_id, message_id, kind, file_id, thumb_file_id)
			VALUES ($1, $2, $3, $4, $5, nullif($6, ''))
			ON CONFLICT DO NOTHING`, // Telegram may deliver an update twice
			id, userID, m.MessageID, m.Media.Kind, m.Media.FileID, m.Media.ThumbFileID,
		); err != nil {
			return fmt.Errorf("insert item media: %w", err)
		}
		return nil
	})
	return id, created, err
}

// SetCaptionPrompt records the bot's message asking for the caption of an item.
func (s *Service) SetCaptionPrompt(ctx context.Context, userID, itemID uuid.UUID, promptID int) error {
	if _, err := s.pool.Exec(ctx,
		`UPDATE items SET caption_prompt_id = $3 WHERE id = $1 AND user_id = $2`, itemID, userID, promptID,
	); err != nil {
		return fmt.Errorf("record caption prompt: %w", err)
	}
	return nil
}

// Caption makes text the content of the item whose caption prompt the user replied to;
// found is false if promptID is no such prompt.
func (s *Service) Caption(ctx context.Context, userID uuid.UUID, promptID int, text string) (bool, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return false, ErrEmptyContent
	}
	var found bool
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var itemID uuid.UUID
		err := tx.QueryRow(ctx, `
			UPDATE items SET content = $3, caption_prompt_id = NULL, updated_at = now()
			WHERE user_id = $1 AND caption_prompt_id = $2
			RETURNING id`, userID, promptID, text).Scan(&itemID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("save caption: %w", err)
		}
		found = true
		return tagFromText(ctx, tx, itemID, text)
	})
	return found, err
}

// Media returns the photos and videos of the user's item, in the order they were sent.
func (s *Service) Media(ctx context.Context, userID, itemID uuid.UUID) ([]Media, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT kind, file_id, coalesce(thumb_file_id, '') FROM item_media
		WHERE item_id = $1 AND user_id = $2
		ORDER BY message_id`, itemID, userID)
	if err != nil {
		return nil, fmt.Errorf("item media: %w", err)
	}
	media, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Media, error) {
		var m Media
		err := row.Scan(&m.Kind, &m.FileID, &m.ThumbFileID)
		return m, err
	})
	if err != nil {
		return nil, fmt.Errorf("item media: %w", err)
	}
	return media, nil
}
