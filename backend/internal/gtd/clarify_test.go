package gtd

import (
	"testing"

	"github.com/google/uuid"
)

// Invalid decisions are rejected before any database access, so no pool is needed.
func TestClarifyValidatesDecision(t *testing.T) {
	s := NewService(nil, nil)
	for _, d := range []Decision{
		Waiting{For: "  "},
		Calendar{},
		Project{Outcome: "", FirstStep: "call"},
		Project{Outcome: "done", FirstStep: " "},
	} {
		if err := s.Clarify(t.Context(), uuid.New(), uuid.New(), d); err == nil {
			t.Errorf("Clarify(%#v): want a validation error", d)
		}
	}
}
