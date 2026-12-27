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

// "rp:<page>:<item>" stops a calendar item repeating, then shows that page of /calendar again.
const stopRepeatPrefix = "rp:"

func stopRepeatButton(page int, e gtd.Entry, n string) Button {
	return Button{Text: "✕↻ " + n, Data: stopRepeatPrefix + strconv.Itoa(page) + ":" + encodeID(e.ID)}
}

// stopRepeat stops an item repeating. An item done or moved elsewhere just refreshes the page.
func (h *Handlers) stopRepeat(ctx context.Context, u identity.User, data string) (Response, error) {
	pageText, itemCode, ok := strings.Cut(strings.TrimPrefix(data, stopRepeatPrefix), ":")
	page, err := strconv.Atoi(pageText)
	if !ok || err != nil || page < 0 {
		return Response{}, fmt.Errorf("bad stop repeat callback %q", data)
	}
	itemID, err := decodeID(itemCode)
	if err != nil {
		return Response{}, err
	}
	notice := ""
	err = h.gtd.SetRecurrence(ctx, u.ID, itemID, "")
	switch {
	case errors.Is(err, gtd.ErrNotOpen):
	case err != nil:
		return Response{}, err
	default:
		item, err := h.gtd.Item(ctx, u.ID, itemID)
		if err != nil {
			return Response{}, err
		}
		notice = fmt.Sprintf(i18n.T(u.Locale, i18n.RepeatStopped), shorten(item.Content, maxListedContent))
	}
	r, err := h.listPage(ctx, u, viewCalendar, page)
	if err != nil {
		return Response{}, err
	}
	if notice != "" {
		r.Text = notice + "\n\n" + r.Text
	}
	return Response{Replace: &r}, nil
}
