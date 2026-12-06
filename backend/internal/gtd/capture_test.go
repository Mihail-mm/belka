package gtd

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

// Validation happens before any database access, so no pool is needed.
func TestCaptureTextRejectsEmpty(t *testing.T) {
	s := NewService(nil, nil)
	if _, err := s.CaptureText(t.Context(), uuid.New(), " \n\t "); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("got %v, want ErrEmptyContent", err)
	}
}
