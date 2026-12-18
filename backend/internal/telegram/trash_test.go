package telegram

import (
	"testing"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

func TestTrashRestoreAndDelete(t *testing.T) {
	x := newHarness(t)
	x.registered()
	junk := x.gtd.put(gtd.ListTrash, "old junk", gtd.Entry{TrashedAt: tbilisiDay(t, 1)})
	mistake := x.gtd.put(gtd.ListTrash, "not junk", gtd.Entry{TrashedAt: tbilisiDay(t, 2)})

	r := last(x.browse(viewTrash))
	wantText(t, r, i18n.T(i18n.EN, i18n.DestTrash))
	wantText(t, r, "1. old junk · 01.12")
	wantText(t, r, "2. not junk · 02.12")

	r = *x.press(r, "↩ 2").Replace
	wantText(t, r, "↩ “not junk” is back in the Inbox.")
	if x.gtd.items[mistake].List != gtd.ListInbox {
		t.Fatal("the item was not restored")
	}

	ask := *x.press(r, "✕ 1").Replace
	wantText(t, ask, "Delete “old junk” for good?")
	back := *x.press(ask, i18n.T(i18n.EN, i18n.BackButton)).Replace
	wantText(t, back, "1. old junk")
	if _, ok := x.gtd.items[junk]; !ok {
		t.Fatal("deleted without confirmation")
	}

	x.gtd.pushPending = true
	wantText(t, *x.press(ask, i18n.T(i18n.EN, i18n.DeleteForeverButton)).Replace, i18n.T(i18n.EN, i18n.GooglePushPending))
	x.gtd.pushPending = false
	r = *x.press(ask, i18n.T(i18n.EN, i18n.DeleteForeverButton)).Replace
	wantText(t, r, "✕ “old junk” is deleted for good.")
	wantText(t, r, i18n.T(i18n.EN, i18n.ListEmpty))
	if _, ok := x.gtd.items[junk]; ok {
		t.Fatal("the item was not deleted")
	}
	// A stale button of a deleted item just shows the trash.
	wantText(t, *x.press(ask, i18n.T(i18n.EN, i18n.DeleteForeverButton)).Replace, i18n.T(i18n.EN, i18n.ListEmpty))
}
