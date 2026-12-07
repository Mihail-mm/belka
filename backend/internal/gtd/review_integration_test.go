//go:build integration

package gtd

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// emptyProject clarifies title into a project whose first step is done, so it has no open step.
func emptyProject(t *testing.T, s *Service, userID uuid.UUID, title string) uuid.UUID {
	t.Helper()
	step := clarified(t, s, userID, title, Project{Outcome: "done", FirstStep: "start", FirstContextID: firstContext(t, s, userID)})
	if err := s.Complete(t.Context(), userID, step); err != nil {
		t.Fatal(err)
	}
	projects, _, err := s.ActiveProjects(t.Context(), userID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if p.Title == title {
			return p.ID
		}
	}
	t.Fatalf("project %q not found", title)
	return uuid.Nil
}

func TestCounts(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	capture(t, s, user, "a")
	capture(t, s, user, "b")
	clarified(t, s, user, "c", Someday{})
	emptyProject(t, s, user, "p")

	for list, want := range map[List]int{ListInbox: 2, ListSomeday: 1, ListWaiting: 0} {
		if n, err := s.Count(t.Context(), user, list); err != nil || n != want {
			t.Errorf("Count(%s) = %d, %v; want %d", list, n, err, want)
		}
	}
	if n, err := s.ActiveProjectCount(t.Context(), user); err != nil || n != 1 {
		t.Errorf("ActiveProjectCount = %d, %v; want 1", n, err)
	}
	if n, err := s.Count(t.Context(), newUser(t, pool), ListInbox); err != nil || n != 0 {
		t.Errorf("another user's Count = %d, %v; want 0", n, err)
	}
}

func TestAddProjectStepAndCompleteProject(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	project := emptyProject(t, s, user, "move")
	ctxID := firstContext(t, s, user)

	if err := s.AddProjectStep(t.Context(), newUser(t, pool), project, uuid.New(), "steal", ctxID); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("another user's project: got %v, want ErrProjectNotFound", err)
	}
	if err := s.AddProjectStep(t.Context(), user, project, uuid.Nil, "no ID", ctxID); err == nil {
		t.Fatal("a step without an ID was added")
	}
	step := uuid.New()
	for range 2 { // a double tap
		if err := s.AddProjectStep(t.Context(), user, project, step, "pack books", ctxID); err != nil {
			t.Fatal(err)
		}
	}
	projects, _, err := s.ActiveProjects(t.Context(), user, 0, 10)
	if err != nil || len(projects) != 1 || projects[0].NextActions != 1 {
		t.Fatalf("projects = %+v, %v; want one with 1 next action", projects, err)
	}

	if err := s.CompleteProject(t.Context(), user, project); !errors.Is(err, ErrProjectHasOpenItems) {
		t.Fatalf("CompleteProject with an open step: got %v, want ErrProjectHasOpenItems", err)
	}
	entries, _, err := s.ListPage(t.Context(), user, ListNext, 0, 10)
	if err != nil || len(entries) != 1 || entries[0].ProjectTitle != "move" {
		t.Fatalf("next actions = %+v, %v; want the step of move", entries, err)
	}
	if err := s.Complete(t.Context(), user, entries[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteProject(t.Context(), user, project); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ActiveProjectCount(t.Context(), user); err != nil || n != 0 {
		t.Fatalf("active projects after completing = %d, %v; want 0", n, err)
	}
	if err := s.CompleteProject(t.Context(), user, project); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("completing twice: got %v, want ErrProjectNotFound", err)
	}
	if err := s.AddProjectStep(t.Context(), user, project, uuid.New(), "late", ctxID); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("step of a done project: got %v, want ErrProjectNotFound", err)
	}
}

func TestAddProjectStepToDeletedContext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	project := emptyProject(t, s, user, "garden")
	extra, err := s.AddContext(t.Context(), user, "Garden")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteContext(t.Context(), user, extra.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AddProjectStep(t.Context(), user, project, uuid.New(), "dig", extra.ID); !errors.Is(err, ErrContextNotFound) {
		t.Fatalf("got %v, want ErrContextNotFound", err)
	}
}

func TestReconsiderSomeday(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	italian := clarified(t, s, user, "learn Italian", Someday{})
	kite := clarified(t, s, user, "build a kite", Someday{})

	if err := s.ReconsiderSomeday(t.Context(), user, italian, ListInbox); err != nil {
		t.Fatal(err)
	}
	if err := s.ReconsiderSomeday(t.Context(), user, kite, ListTrash); err != nil {
		t.Fatal(err)
	}
	if it, err := s.OldestInbox(t.Context(), user); err != nil || it.ID != italian {
		t.Fatalf("inbox = %+v, %v; want the reconsidered item", it, err)
	}
	if n, err := s.Count(t.Context(), user, ListSomeday); err != nil || n != 0 {
		t.Fatalf("someday count = %d, %v; want 0", n, err)
	}
	if err := s.ReconsiderSomeday(t.Context(), user, kite, ListInbox); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("not a someday item any more: got %v, want ErrNotOpen", err)
	}
}

func TestReviewsAreRecordedOnce(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	count := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM reviews WHERE user_id = $1`, user).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if _, ok, err := s.LastReview(t.Context(), user); err != nil || ok {
		t.Fatalf("LastReview before any = %v, %v; want none", ok, err)
	}

	first, second := uuid.New(), uuid.New()
	if finished, err := s.ReviewFinished(t.Context(), user, first); err != nil || finished {
		t.Fatalf("ReviewFinished before finishing = %v, %v; want false", finished, err)
	}
	for _, id := range []uuid.UUID{first, first, second, second} { // each one pressed twice
		if err := s.CompleteReview(t.Context(), user, id); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 2 {
		t.Fatalf("reviews = %d, want 2", n)
	}
	if finished, err := s.ReviewFinished(t.Context(), user, first); err != nil || !finished {
		t.Fatalf("ReviewFinished after finishing = %v, %v; want true", finished, err)
	}
	if finished, err := s.ReviewFinished(t.Context(), newUser(t, pool), first); err != nil || finished {
		t.Fatalf("another user's ReviewFinished = %v, %v; want false", finished, err)
	}
	at, ok, err := s.LastReview(t.Context(), user)
	if err != nil || !ok || time.Since(at) > time.Minute {
		t.Fatalf("LastReview = %v, %v, %v; want just now", at, ok, err)
	}
}
