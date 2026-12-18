package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// inputStep is a free-text answer the bot is waiting for.
type inputStep string

const (
	stepNone           inputStep = ""
	stepWaitingFor     inputStep = "waiting_for"
	stepWaitingChoice  inputStep = "waiting_choice" // by when it is expected, chosen with a button
	stepWaitingDate    inputStep = "waiting_date"   // the same, typed
	stepDate           inputStep = "date"
	stepTitle          inputStep = "title" // a shorter title; the rest of the text goes to the description
	stepOutcome        inputStep = "project_outcome"
	stepPlan           inputStep = "project_plan"
	stepFirstStep      inputStep = "project_first_step"
	stepProjectContext inputStep = "project_context"
	stepNewContext     inputStep = "context_new"    // name of a context to add
	stepRenameContext  inputStep = "context_rename" // new name of ContextID
	stepTimezone       inputStep = "timezone"
	stepDailyTime      inputStep = "daily_time"     // time of the daily inbox processing
	stepWeeklyTime     inputStep = "weekly_time"    // time of the weekly review
	stepMorningTime    inputStep = "morning_time"   // time of the morning agenda
	stepEveningTime    inputStep = "evening_time"   // time of the evening agenda
	stepReviewStep     inputStep = "review_step"    // next step of ProjectID, typed during the review
	stepReviewContext  inputStep = "review_context" // its context, chosen with a button
)

// Dialog is the bot's per-user state between messages: which item is being
// clarified and which free-text answer is expected. Button answers are carried
// in callback data and need no state.
//
// Only a reply to the latest prompt (PromptID) answers the dialog; any other
// text is captured to the Inbox, so capture never breaks mid-dialog.
type Dialog struct {
	ItemID    uuid.UUID `json:"item_id"`
	Step      inputStep `json:"step"`
	PromptID  int       `json:"prompt_id,omitempty"` // Telegram message ID of the latest question
	ContextID uuid.UUID `json:"context_id"`          // the context being renamed
	Outcome   string    `json:"outcome,omitempty"`
	Plan      string    `json:"plan,omitempty"`
	FirstStep string    `json:"first_step,omitempty"`
	// WaitingFor is whom the item being clarified waits for, until its expected date is chosen.
	WaitingFor string `json:"waiting_for,omitempty"`
	// Weekly review: the review, the project getting a next step, its position in the review,
	// the typed step and its ID, chosen when it is asked for, so that it is added once.
	ReviewID  uuid.UUID `json:"review_id"`
	ProjectID uuid.UUID `json:"project_id"`
	Position  int       `json:"position,omitempty"`
	Action    string    `json:"action,omitempty"`
	StepID    uuid.UUID `json:"step_id"`
}

// PGDialogs stores dialogs in the tg_dialog_states table.
type PGDialogs struct {
	pool *pgxpool.Pool
}

// NewPGDialogs returns a dialog store backed by pool.
func NewPGDialogs(pool *pgxpool.Pool) *PGDialogs {
	return &PGDialogs{pool: pool}
}

// Load returns the user's dialog, or a zero Dialog (Step == stepNone) if there is none.
func (s *PGDialogs) Load(ctx context.Context, userID uuid.UUID) (Dialog, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT state FROM tg_dialog_states WHERE user_id = $1`, userID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Dialog{}, nil
	}
	if err != nil {
		return Dialog{}, fmt.Errorf("load dialog: %w", err)
	}
	var d Dialog
	if err := json.Unmarshal(raw, &d); err != nil {
		return Dialog{}, fmt.Errorf("decode dialog: %w", err)
	}
	return d, nil
}

// Save stores the user's dialog, replacing the previous one.
func (s *PGDialogs) Save(ctx context.Context, userID uuid.UUID, d Dialog) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("encode dialog: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO tg_dialog_states (user_id, state) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET state = EXCLUDED.state, updated_at = now()`,
		userID, raw,
	); err != nil {
		return fmt.Errorf("save dialog: %w", err)
	}
	return nil
}

// Clear removes the user's dialog, if any.
func (s *PGDialogs) Clear(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM tg_dialog_states WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("clear dialog: %w", err)
	}
	return nil
}
