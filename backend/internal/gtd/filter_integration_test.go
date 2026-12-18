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

func TestFilters(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	userID := newUser(t, pool)
	ctx := t.Context()
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

	milk := capture(t, s, userID, "buy milk #home")
	captureMessage(t, s, userID, Message{MessageID: 1, Content: "receipt", Media: &Media{Kind: MediaPhoto, FileID: "p"}, Forward: Forward{From: "Shop"}})
	nino := capture(t, s, userID, "call Nino")
	capture(t, s, userID, "plain 100%")
	if _, err := pool.Exec(ctx, `UPDATE items SET created_at = $2 WHERE id = $1`, milk, day(1).Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddComment(ctx, userID, nino, "about the Trip"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProperties(ctx, userID, nino, []Property{{"area", "Work"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetText(ctx, userID, nino, "call Nino", "ask about the contract"); err != nil {
		t.Fatal(err)
	}

	inbox := func(f Filter) []string {
		t.Helper()
		entries, _, err := s.FilteredPage(ctx, userID, ListInbox, f, 10)
		if err != nil {
			t.Fatalf("filter %+v: %v", f, err)
		}
		return contents(entries)
	}
	for name, c := range map[string]struct {
		f    Filter
		want []string
	}{
		"none":                 {Filter{}, []string{"buy milk #home", "receipt", "call Nino", "plain 100%"}},
		"created in a day":     {Filter{TimeBy: ByCreated, From: day(1), To: day(2)}, []string{"buy milk #home"}},
		"created since":        {Filter{TimeBy: ByCreated, From: day(2)}, []string{"receipt", "call Nino", "plain 100%"}},
		"media":                {Filter{Sources: []string{SourceMedia}}, []string{"receipt"}},
		"forwarded":            {Filter{Sources: []string{SourceForwarded}}, []string{"receipt"}},
		"voice or media":       {Filter{Sources: []string{SourceVoice, SourceMedia}}, []string{"receipt"}},
		"tag":                  {Filter{Tags: []string{"#Home"}}, []string{"buy milk #home"}},
		"all tags":             {Filter{Tags: []string{"home", "work"}}, []string{}},
		"property":             {Filter{Properties: []Property{{"area", "Work"}}}, []string{"call Nino"}},
		"other value":          {Filter{Properties: []Property{{"area", "Home"}}}, []string{}},
		"query in text":        {Filter{Query: "MILK"}, []string{"buy milk #home"}},
		"query in comment":     {Filter{Query: "trip"}, []string{"call Nino"}},
		"query in description": {Filter{Query: "contract"}, []string{"call Nino"}},
		"query literal %":      {Filter{Query: "0%"}, []string{"plain 100%"}},
		"query no match":       {Filter{Query: "m%k"}, []string{}},
		"has media":            {Filter{HasMedia: true}, []string{"receipt"}},
		"has comments":         {Filter{HasComments: true}, []string{"call Nino"}},
		"text with notes":      {Filter{Sources: []string{SourceText}, HasComments: true}, []string{"call Nino"}},
	} {
		if got := inbox(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}

	moveTo := func(content string, d Decision) {
		t.Helper()
		if err := s.Move(ctx, userID, capture(t, s, userID, content), d); err != nil {
			t.Fatalf("move %q: %v", content, err)
		}
	}
	moveTo("dentist", Calendar{DueAt: day(20).Add(9 * time.Hour)})
	moveTo("answer from Nino", Waiting{For: "Nino", ExpectedAt: day(22)})
	moveTo("answer from Bob", Waiting{For: "Bob"})
	page := func(list List, f Filter) []string {
		t.Helper()
		entries, _, err := s.FilteredPage(ctx, userID, list, f, 10)
		if err != nil {
			t.Fatal(err)
		}
		return contents(entries)
	}
	if got := page(ListCalendar, Filter{TimeBy: ByDue, From: day(20), To: day(21)}); !slices.Equal(got, []string{"dentist"}) {
		t.Errorf("calendar due on the 20th = %q", got)
	}
	if got := page(ListCalendar, Filter{TimeBy: ByDue, From: day(21)}); len(got) != 0 {
		t.Errorf("calendar due from the 21st = %q", got)
	}
	if got := page(ListWaiting, Filter{TimeBy: ByDue}); !slices.Equal(got, []string{"answer from Nino"}) {
		t.Errorf("waiting with a due day = %q, want the one expected", got)
	}

	contexts, err := s.Contexts(ctx, userID)
	if err != nil || len(contexts) < 2 {
		t.Fatalf("contexts = %v, %v", contexts, err)
	}
	moveTo("at home", Next{ContextID: contexts[0].ID})
	moveTo("elsewhere", Next{ContextID: contexts[1].ID})
	moveTo("renovate", Project{Outcome: "kitchen done", FirstStep: "call builder", FirstContextID: contexts[1].ID})
	projects, _, err := s.ActiveProjects(ctx, userID, 0, 10)
	if err != nil || len(projects) != 1 {
		t.Fatalf("projects = %v, %v", projects, err)
	}
	if got := page(ListNext, Filter{ContextIDs: []uuid.UUID{contexts[0].ID}}); !slices.Equal(got, []string{"at home"}) {
		t.Errorf("next in %s = %q", contexts[0].Name, got)
	}
	if got := page(ListNext, Filter{ProjectIDs: []uuid.UUID{projects[0].ID}}); !slices.Equal(got, []string{"call builder"}) {
		t.Errorf("next of the project = %q", got)
	}

	for _, bad := range []Filter{
		{From: day(1)},
		{TimeBy: "updated"},
		{Sources: []string{"fax"}},
	} {
		if _, _, err := s.FilteredPage(ctx, userID, ListInbox, bad, 10); !errors.Is(err, ErrBadFilter) {
			t.Errorf("filter %+v: err = %v, want ErrBadFilter", bad, err)
		}
	}
}
