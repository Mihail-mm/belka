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

func planContents(plan []PlanItem) []string {
	out := make([]string, 0, len(plan))
	for _, it := range plan {
		out = append(out, it.Content)
	}
	return out
}

func TestDayPlan(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	now := time.Now()
	day := LocalDay(now, tbilisi)
	ctxID := firstContext(t, s, user)

	clarified(t, s, user, "standup", Calendar{DueAt: day.From.Add(10 * time.Hour)})
	clarified(t, s, user, "tomorrow", Calendar{DueAt: day.To.Add(10 * time.Hour)})
	report := clarified(t, s, user, "report", Next{ContextID: ctxID})
	bank := clarified(t, s, user, "call bank", Next{ContextID: ctxID})
	clarified(t, s, user, "not planned", Next{ContextID: ctxID})
	waiting := clarified(t, s, user, "contract", Waiting{For: "Nino"})

	for _, id := range []uuid.UUID{bank, report} {
		if planned, err := s.TogglePlan(ctx, user, id, day); err != nil || !planned {
			t.Fatalf("TogglePlan = %v, %v", planned, err)
		}
	}
	if _, err := s.TogglePlan(ctx, user, waiting, day); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("planning a waiting item: %v, want ErrNotOpen", err)
	}
	if _, err := s.TogglePlan(ctx, newUser(t, pool), report, day); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("planning another user's item: %v, want ErrNotOpen", err)
	}

	plan, err := s.DayPlan(ctx, user, day, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(planContents(plan), []string{"standup", "call bank", "report"}) {
		t.Fatalf("plan = %v, want the day's calendar, then the chosen next actions as chosen", planContents(plan))
	}
	if other, _ := s.DayPlan(ctx, user, LocalDay(day.To, tbilisi), now); !slices.Equal(planContents(other), []string{"tomorrow"}) {
		t.Fatalf("tomorrow's plan = %v", planContents(other))
	}

	if planned, err := s.TogglePlan(ctx, user, bank, day); err != nil || planned {
		t.Fatalf("second TogglePlan = %v, %v; want it taken out", planned, err)
	}
	if err := s.Complete(ctx, user, report); err != nil {
		t.Fatal(err)
	}
	plan, _ = s.DayPlan(ctx, user, day, now)
	if !slices.Equal(planContents(plan), []string{"standup", "report"}) || !plan[1].Done {
		t.Fatalf("plan = %+v, want the done item kept and marked", plan)
	}
}

func TestTimeLog(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	day := LocalDay(time.Now(), tbilisi)
	ctxID := firstContext(t, s, user)
	report := clarified(t, s, user, "report", Next{ContextID: ctxID})
	bank := clarified(t, s, user, "call bank", Next{ContextID: ctxID})

	if err := s.StartTimer(ctx, user, report, day); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE time_entries SET started_at = now() - interval '20 minutes' WHERE item_id = $1`, report); err != nil {
		t.Fatal(err)
	}
	timer, running, err := s.RunningTimer(ctx, user)
	if err != nil || !running || timer.ItemID != report || timer.Content != "report" {
		t.Fatalf("RunningTimer = %+v, %v, %v", timer, running, err)
	}
	if spent, _ := s.TimeOn(ctx, user, day, time.Now()); spent < 20*time.Minute || spent > 21*time.Minute {
		t.Fatalf("time with the timer running = %v, want 20 min", spent)
	}

	// Starting another timer stops the first.
	if err := s.StartTimer(ctx, user, bank, day); err != nil {
		t.Fatal(err)
	}
	if timer, _, _ := s.RunningTimer(ctx, user); timer.ItemID != bank {
		t.Fatalf("running = %+v, want the second item", timer)
	}
	// Completing an item stops its timer.
	if err := s.Complete(ctx, user, bank); err != nil {
		t.Fatal(err)
	}
	if _, running, _ := s.RunningTimer(ctx, user); running {
		t.Fatal("the timer of a completed item still runs")
	}
	if stopped, err := s.StopTimer(ctx, user); err != nil || stopped {
		t.Fatalf("StopTimer without a timer = %v, %v", stopped, err)
	}
	if err := s.StartTimer(ctx, user, bank, day); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("timer on a done item: %v, want ErrNotOpen", err)
	}

	if err := s.LogTime(ctx, user, bank, day, 45*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.LogTime(ctx, newUser(t, pool), bank, day, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("logging another user's item: %v, want ErrNotFound", err)
	}
	done, err := s.DoneOn(ctx, user, day)
	if err != nil || len(done) != 1 || done[0].ID != bank || done[0].Spent < 45*time.Minute {
		t.Fatalf("DoneOn = %+v, %v", done, err)
	}
	spent, err := s.TimeOn(ctx, user, day, time.Now())
	if err != nil || spent < 65*time.Minute || spent > 66*time.Minute {
		t.Fatalf("TimeOn = %v, %v; want 20 + 0 + 45 min", spent, err)
	}
}
