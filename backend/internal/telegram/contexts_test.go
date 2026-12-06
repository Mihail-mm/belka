package telegram

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

func (x *harness) contexts() Response { return x.must(x.h.Contexts(x.t.Context(), tgUser)) }

// pressTrash presses the 🗑 button in the row of the named context.
func (x *harness) pressTrash(r Reply, name string) Response {
	x.t.Helper()
	for _, row := range r.Keyboard {
		if len(row) == 2 && row[0].Text == name {
			return x.must(x.h.Callback(x.t.Context(), tgUser, row[1].Data))
		}
	}
	x.t.Fatalf("no context %q in %v", name, r.Keyboard)
	return Response{}
}

func names(cs []gtd.Context) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestContextsView(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := last(x.contexts())
	wantText(t, r, i18n.T(i18n.EN, i18n.ContextsTitle))
	// One row per context (name to rename, 🗑 to delete), then "add".
	if len(r.Keyboard) != len(x.gtd.contexts)+1 || r.Keyboard[0][0].Text != "Home" || r.Keyboard[0][1].Text != "🗑" {
		t.Fatalf("keyboard = %v", r.Keyboard)
	}
	if got := r.Keyboard[len(r.Keyboard)-1][0].Text; got != i18n.T(i18n.EN, i18n.AddContextButton) {
		t.Fatalf("last button = %q, want add", got)
	}
}

func TestAddContext(t *testing.T) {
	x := newHarness(t)
	u := x.registered()

	r := x.press(last(x.contexts()), i18n.T(i18n.EN, i18n.AddContextButton))
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskContextName))

	// A taken name asks again; the dialog goes on with the new prompt.
	wantText(t, last(x.answer("home")), i18n.T(i18n.EN, i18n.ContextNameTaken))
	r = x.answer(" Shop ")

	wantText(t, last(r), fmt.Sprintf(i18n.T(i18n.EN, i18n.ContextAdded), "Shop"))
	if got := names(x.gtd.contexts); got[len(got)-1] != "Shop" {
		t.Fatalf("contexts = %v, want Shop added last", got)
	}
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("dialog was not cleared")
	}
}

func TestRenameContext(t *testing.T) {
	x := newHarness(t)
	x.registered()

	r := x.press(last(x.contexts()), "Calls")
	wantText(t, last(r), fmt.Sprintf(i18n.T(i18n.EN, i18n.AskContextRename), "Calls"))
	r = x.answer("Phone")

	wantText(t, last(r), fmt.Sprintf(i18n.T(i18n.EN, i18n.ContextRenamed), "Calls", "Phone"))
	if x.gtd.contexts[1].Name != "Phone" {
		t.Fatalf("contexts = %v", names(x.gtd.contexts))
	}
}

func TestDeleteContextAsksToConfirm(t *testing.T) {
	x := newHarness(t)
	x.registered()
	view := last(x.contexts())

	confirm := x.pressTrash(view, "Work").Replace
	wantText(t, *confirm, fmt.Sprintf(i18n.T(i18n.EN, i18n.AskDeleteContext), "Work"))

	kept := x.press(*confirm, i18n.T(i18n.EN, i18n.No)).Replace
	wantText(t, *kept, i18n.T(i18n.EN, i18n.ContextsTitle))
	if len(x.gtd.contexts) != 3 {
		t.Fatal("No deleted the context")
	}

	deleted := x.press(*confirm, i18n.T(i18n.EN, i18n.Yes)).Replace
	wantText(t, *deleted, fmt.Sprintf(i18n.T(i18n.EN, i18n.ContextDeleted), "Work"))
	if got := names(x.gtd.contexts); len(got) != 2 || got[0] != "Home" || got[1] != "Calls" {
		t.Fatalf("contexts = %v", got)
	}

	// The old message's buttons for the deleted context just refresh the view.
	stale := x.press(view, "Work").Replace
	wantText(t, *stale, i18n.T(i18n.EN, i18n.ContextsTitle))
}

func TestDeleteContextRefusals(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.contextsInUse = map[uuid.UUID]bool{x.gtd.contexts[0].ID: true}

	confirm := x.pressTrash(last(x.contexts()), "Home").Replace
	r := x.press(*confirm, i18n.T(i18n.EN, i18n.Yes)).Replace
	wantText(t, *r, fmt.Sprintf(i18n.T(i18n.EN, i18n.ContextInUse), "Home"))

	x.gtd.contexts = x.gtd.contexts[:1]
	x.gtd.contextsInUse = nil
	confirm = x.pressTrash(last(x.contexts()), "Home").Replace
	r = x.press(*confirm, i18n.T(i18n.EN, i18n.Yes)).Replace
	wantText(t, *r, i18n.T(i18n.EN, i18n.ContextLast))
	if len(x.gtd.contexts) != 1 {
		t.Fatal("the last context was deleted")
	}
}

func TestNoAddButtonAtTheLimit(t *testing.T) {
	x := newHarness(t)
	x.registered()
	for len(x.gtd.contexts) < gtd.MaxContexts {
		x.gtd.contexts = append(x.gtd.contexts, gtd.Context{ID: uuid.New(), Name: uuid.NewString()})
	}
	r := last(x.contexts())
	if len(r.Keyboard) != gtd.MaxContexts {
		t.Fatalf("keyboard has %d rows, want only the %d contexts", len(r.Keyboard), gtd.MaxContexts)
	}
}
