//go:build integration

package gtd

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// clarified captures content and clarifies it with d.
func clarified(t *testing.T, s *Service, userID uuid.UUID, content string, d Decision) uuid.UUID {
	t.Helper()
	id := capture(t, s, userID, content)
	if err := s.Clarify(t.Context(), userID, id, d); err != nil {
		t.Fatal(err)
	}
	return id
}

func contents(entries []Entry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Content)
	}
	return out
}

func TestListPageNextIsGroupedByContext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	contexts, err := s.Contexts(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	home, work := contexts[0], contexts[1]

	clarified(t, s, user, "w1", Next{ContextID: work.ID})
	clarified(t, s, user, "h1", Next{ContextID: home.ID})
	clarified(t, s, user, "w2", Next{ContextID: work.ID})
	done := clarified(t, s, user, "h2", Next{ContextID: home.ID})
	if err := s.Complete(t.Context(), user, done); err != nil {
		t.Fatal(err)
	}
	clarified(t, s, newUser(t, pool), "foreign", Someday{})

	entries, more, err := s.ListPage(t.Context(), user, ListNext, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := contents(entries), []string{"h1", "w1", "w2"}; !slices.Equal(got, want) || more {
		t.Fatalf("next = %v (more %v), want %v without more", got, more, want)
	}
	if entries[0].ContextName != home.Name || entries[1].ContextName != work.Name {
		t.Fatalf("context names = %q, %q", entries[0].ContextName, entries[1].ContextName)
	}
}

func TestListPagePagination(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	for _, c := range []string{"a", "b", "c"} {
		clarified(t, s, user, c, Someday{})
	}

	page0, more0, err := s.ListPage(t.Context(), user, ListSomeday, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	page1, more1, err := s.ListPage(t.Context(), user, ListSomeday, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(contents(page0), []string{"a", "b"}) || !more0 || !slices.Equal(contents(page1), []string{"c"}) || more1 {
		t.Fatalf("pages = %v (more %v), %v (more %v)", contents(page0), more0, contents(page1), more1)
	}
}

func TestListPageCalendarAndWaitingFields(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	later := time.Date(2030, 5, 2, 10, 0, 0, 0, time.UTC)
	sooner := time.Date(2030, 5, 1, 0, 0, 0, 0, time.UTC)
	clarified(t, s, user, "later", Calendar{DueAt: later})
	clarified(t, s, user, "sooner", Calendar{DueAt: sooner, AllDay: true})
	clarified(t, s, user, "report", Waiting{For: "Nino"})

	cal, _, err := s.ListPage(t.Context(), user, ListCalendar, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(contents(cal), []string{"sooner", "later"}) || !cal[0].DueAt.Equal(sooner) || !cal[0].DueAllDay || cal[1].DueAllDay {
		t.Fatalf("calendar = %+v", cal)
	}

	waiting, _, err := s.ListPage(t.Context(), user, ListWaiting, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(waiting) != 1 || waiting[0].WaitingFor != "Nino" || waiting[0].WaitingSince.IsZero() {
		t.Fatalf("waiting = %+v", waiting)
	}

	if _, _, err := s.ListPage(t.Context(), user, ListTrash, 0, 10); err == nil {
		t.Fatal("the trash is not browsed: want an error")
	}
}

func TestComplete(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)

	waiting := clarified(t, s, user, "report", Waiting{For: "Nino"})
	if err := s.Complete(ctx, user, waiting); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(ctx, user, waiting); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("second complete: got %v, want ErrNotOpen", err)
	}

	someday := clarified(t, s, user, "learn piano", Someday{})
	if err := s.Complete(ctx, user, someday); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("complete someday: got %v, want ErrNotOpen", err)
	}

	calendar := clarified(t, s, user, "dentist", Calendar{DueAt: time.Now().Add(time.Hour)})
	if err := s.Complete(ctx, newUser(t, pool), calendar); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("complete another user's item: got %v, want ErrNotOpen", err)
	}
}

func TestCompletedBetween(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	for _, content := range []string{"report", "invoice"} {
		if err := s.Complete(ctx, user, clarified(t, s, user, content, Waiting{For: "Nino"})); err != nil {
			t.Fatal(err)
		}
	}
	clarified(t, s, user, "still open", Waiting{For: "Nino"})
	if err := s.Complete(ctx, newUser(t, pool), clarified(t, s, user, "not mine", Waiting{For: "Nino"})); !errors.Is(err, ErrNotOpen) {
		t.Fatal(err)
	}

	now := time.Now()
	done, err := s.CompletedBetween(ctx, user, now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done, []string{"report", "invoice"}) {
		t.Fatalf("done = %v", done)
	}
	if done, _ := s.CompletedBetween(ctx, user, now.Add(time.Hour), now.Add(2*time.Hour)); len(done) != 0 {
		t.Fatalf("done later = %v, want none", done)
	}
}

func TestActiveProjectsCountNextActions(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	step := clarified(t, s, user, "kitchen", Project{Outcome: "new kitchen", FirstStep: "call", FirstContextID: firstContext(t, s, user)})
	clarified(t, s, user, "garden", Project{Outcome: "roses", FirstStep: "buy seeds", FirstContextID: firstContext(t, s, user)})

	projects, more, err := s.ActiveProjects(ctx, user, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 2 || more || projects[0].Title != "kitchen" || projects[0].NextActions != 1 {
		t.Fatalf("projects = %+v (more %v)", projects, more)
	}

	if err := s.Complete(ctx, user, step); err != nil {
		t.Fatal(err)
	}
	projects, _, err = s.ActiveProjects(ctx, user, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if projects[0].NextActions != 0 {
		t.Fatalf("after the step is done: next actions = %d, want 0", projects[0].NextActions)
	}
}

// CalendarUntil returns open items due by the moment, overdue ones included, by date, in pages.
func TestCalendarUntil(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	now := time.Now().Truncate(time.Microsecond) // Postgres precision, so "edge" is exactly until
	until := now.Add(14 * 24 * time.Hour)
	clarified(t, s, user, "beyond", Calendar{DueAt: until.Add(time.Minute)})
	clarified(t, s, user, "edge", Calendar{DueAt: until})
	clarified(t, s, user, "soon", Calendar{DueAt: now.Add(time.Hour)})
	clarified(t, s, user, "overdue", Calendar{DueAt: now.Add(-48 * time.Hour)})
	done := clarified(t, s, user, "done", Calendar{DueAt: now.Add(2 * time.Hour)})
	if err := s.Complete(t.Context(), user, done); err != nil {
		t.Fatal(err)
	}
	clarified(t, s, newUser(t, pool), "someone else's", Calendar{DueAt: now.Add(time.Hour)})

	first, more, err := s.CalendarUntil(t.Context(), user, until, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	second, last, err := s.CalendarUntil(t.Context(), user, until, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := contents(append(first, second...)); !more || last || !slices.Equal(got, []string{"overdue", "soon", "edge"}) {
		t.Fatalf("pages = %v (more %v, then %v); want [overdue soon] [edge]", got, more, last)
	}
}

func TestCalendarItemsAreMarkedForGooglePush(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	marked := func(itemID uuid.UUID) bool {
		t.Helper()
		var marked bool
		if err := pool.QueryRow(ctx,
			`SELECT google_push_at IS NOT NULL FROM items WHERE id = $1`, itemID,
		).Scan(&marked); err != nil {
			t.Fatal(err)
		}
		return marked
	}

	calendar := clarified(t, s, user, "dentist", Calendar{DueAt: time.Now().Add(time.Hour)})
	if !marked(calendar) {
		t.Fatal("a new calendar item is not marked for a push")
	}
	if _, err := pool.Exec(ctx, `UPDATE items SET google_push_at = NULL WHERE id = $1`, calendar); err != nil {
		t.Fatal(err) // as if the worker pushed it
	}
	if err := s.Complete(ctx, user, calendar); err != nil {
		t.Fatal(err)
	}
	if !marked(calendar) {
		t.Fatal("a completed calendar item is not marked for a push")
	}

	waiting := clarified(t, s, user, "report", Waiting{For: "Nino"})
	if err := s.Complete(ctx, user, waiting); err != nil {
		t.Fatal(err)
	}
	if marked(waiting) {
		t.Fatal("a waiting-for item is marked for a push to Google")
	}
}
