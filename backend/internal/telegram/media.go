package telegram

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// showMediaPrefix is the callback data of a list's "🖼 N" button: "md:<item>".
const showMediaPrefix = "md:"

// Message captures a photo, a video or a forwarded text. A message joining the item of
// its album gets no answer: the album's first one does. Media without a caption asks for
// one; until the user replies with it, the item is not offered for clarifying.
func (h *Handlers) Message(ctx context.Context, telegramID int64, m gtd.Message) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	id, created, err := h.gtd.CaptureMessage(ctx, u.ID, m)
	if err != nil || !created {
		return Response{}, err
	}
	captioned := strings.TrimSpace(m.Content) != ""
	if !captioned && m.MediaGroupID != "" {
		if captioned, err = h.albumCaptioned(ctx, u.ID, id); err != nil {
			return Response{}, err
		}
	}
	if captioned {
		return send(Reply{Text: i18n.T(u.Locale, i18n.Captured)}), nil
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.AskCaption), CaptionFor: id}), nil
}

// albumCaptioned waits for the rest of an album and reports whether one of its
// messages brought a caption.
func (h *Handlers) albumCaptioned(ctx context.Context, userID, itemID uuid.UUID) (bool, error) {
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-time.After(h.albumWait):
	}
	item, err := h.gtd.Item(ctx, userID, itemID)
	if err != nil {
		return false, err
	}
	return item.Content != "", nil
}

// CaptionPrompted records the Telegram message ID of a sent caption question, so that
// a reply to it becomes the item's content.
func (h *Handlers) CaptionPrompted(ctx context.Context, telegramID int64, itemID uuid.UUID, messageID int) error {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("caption prompt sent to an unregistered user")
	}
	return h.gtd.SetCaptionPrompt(ctx, u.ID, itemID, messageID)
}

// withMedia puts the item's photos and videos before r, as their own message.
func (h *Handlers) withMedia(ctx context.Context, userID, itemID uuid.UUID, r Reply) ([]Reply, error) {
	media, err := h.gtd.Media(ctx, userID, itemID)
	if err != nil {
		return nil, err
	}
	if len(media) == 0 {
		return []Reply{r}, nil
	}
	return []Reply{{Media: media}, r}, nil
}

// showMedia sends an item's photos and videos with its text on a list's "🖼 N" press.
func (h *Handlers) showMedia(ctx context.Context, u identity.User, data string) (Response, error) {
	itemID, err := decodeID(strings.TrimPrefix(data, showMediaPrefix))
	if err != nil {
		return Response{}, err
	}
	item, err := h.gtd.Item(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotFound) {
		return send(Reply{Text: i18n.T(u.Locale, i18n.ItemGone)}), nil
	}
	if err != nil {
		return Response{}, err
	}
	replies, err := h.withMedia(ctx, u.ID, itemID, Reply{Text: itemText(item)})
	if err != nil {
		return Response{}, err
	}
	return send(replies...), nil
}

// itemText is an item's content with where it was forwarded from.
func itemText(item gtd.Item) string {
	text := shown(item.Content)
	if item.Description != "" {
		text += "\n\n" + shown(item.Description)
	}
	if item.Forward.From != "" {
		text += "\n\n↪ " + item.Forward.From
	}
	if item.Forward.URL != "" {
		text += "\n" + item.Forward.URL
	}
	return text
}
