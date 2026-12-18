package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// The trash (/trash). Callback data "tr:<act>:<page>:<item>":
//
//	r  restore the item to the Inbox, then show the page again
//	a  ask whether to delete it for good
//	d  delete it for good, then show the page again
const trashPrefix = "tr:"

const (
	trashRestore = "r"
	trashAsk     = "a"
	trashDelete  = "d"
)

// trashButtons are the "↩ N" and "✕ N" buttons of a trashed item.
func trashButtons(page int, e gtd.Entry, n string) (restore, remove Button) {
	data := func(act string) string {
		return trashPrefix + act + ":" + strconv.Itoa(page) + ":" + encodeID(e.ID)
	}
	return Button{Text: "↩ " + n, Data: data(trashRestore)}, Button{Text: "✕ " + n, Data: data(trashAsk)}
}

// trashAction restores or deletes a trashed item. An item restored or deleted
// elsewhere just refreshes the page.
func (h *Handlers) trashAction(ctx context.Context, u identity.User, data string) (Response, error) {
	parts := strings.Split(strings.TrimPrefix(data, trashPrefix), ":")
	if len(parts) != 3 {
		return Response{}, fmt.Errorf("bad trash callback %q", data)
	}
	page, err := strconv.Atoi(parts[1])
	if err != nil || page < 0 {
		return Response{}, fmt.Errorf("bad page in trash callback %q", data)
	}
	itemID, err := decodeID(parts[2])
	if err != nil {
		return Response{}, err
	}
	item, err := h.gtd.Item(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotFound) {
		return h.trashPage(ctx, u, page, "")
	}
	if err != nil {
		return Response{}, err
	}
	content := shorten(item.Content, maxListedContent)

	switch parts[0] {
	case trashAsk:
		yes := Button{Text: i18n.T(u.Locale, i18n.DeleteForeverButton), Data: trashPrefix + trashDelete + ":" + parts[1] + ":" + parts[2]}
		back := Button{Text: i18n.T(u.Locale, i18n.BackButton), Data: pagePrefix + string(viewTrash) + ":" + parts[1]}
		r := Reply{Text: fmt.Sprintf(i18n.T(u.Locale, i18n.ConfirmDeleteForever), content), Keyboard: [][]Button{{yes, back}}}
		return Response{Replace: &r}, nil
	case trashRestore:
		err := h.gtd.Restore(ctx, u.ID, itemID)
		if errors.Is(err, gtd.ErrNotInTrash) {
			return h.trashPage(ctx, u, page, "")
		}
		if err != nil {
			return Response{}, err
		}
		return h.trashPage(ctx, u, page, fmt.Sprintf(i18n.T(u.Locale, i18n.Restored), content))
	case trashDelete:
		err := h.gtd.DeleteForever(ctx, u.ID, itemID)
		switch {
		case errors.Is(err, gtd.ErrNotInTrash):
			return h.trashPage(ctx, u, page, "")
		case errors.Is(err, gtd.ErrPushPending):
			return h.trashPage(ctx, u, page, i18n.T(u.Locale, i18n.GooglePushPending))
		case err != nil:
			return Response{}, err
		}
		return h.trashPage(ctx, u, page, fmt.Sprintf(i18n.T(u.Locale, i18n.DeletedForever), content))
	default:
		return Response{}, fmt.Errorf("unknown trash action in %q", data)
	}
}

// trashPage shows the page of the trash in place, with notice above it.
func (h *Handlers) trashPage(ctx context.Context, u identity.User, page int, notice string) (Response, error) {
	r, err := h.listPage(ctx, u, viewTrash, page)
	if err != nil {
		return Response{}, err
	}
	if notice != "" {
		r.Text = notice + "\n\n" + r.Text
	}
	return Response{Replace: &r}, nil
}
