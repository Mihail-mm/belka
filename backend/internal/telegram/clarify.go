package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// The clarify flow (docs/design/uml.md §3). Every question is a yes/no button pair;
// callback data "q:<question>:<y|n>:<item>" carries the whole state, so buttons need
// no server-side dialog. Free-text answers (who, when, project details) use Dialog.

type question string

const (
	qActionable question = "a"
	qUseful     question = "u"
	qMine       question = "m"
	qNow        question = "n"
	qFixedDate  question = "d"
	qSingleStep question = "s"
	qTwoMinutes question = "t"
	qDoItNow    question = "x"
)

var questionText = map[question]i18n.Key{
	qActionable: i18n.QActionable,
	qUseful:     i18n.QUseful,
	qMine:       i18n.QMine,
	qNow:        i18n.QNow,
	qFixedDate:  i18n.QFixedDate,
	qSingleStep: i18n.QSingleStep,
	qTwoMinutes: i18n.QTwoMinutes,
	qDoItNow:    i18n.QDoItNow,
}

const (
	questionPrefix = "q:"
	contextPrefix  = "cx:"
	retitlePrefix  = "rt:"
	answerYes      = "y"
	answerNo       = "n"
)

// maxShownContent limits how much of an item is quoted in bot messages.
const maxShownContent = 300

// nextInboxItem asks the first question about the oldest Inbox item, or reports inbox zero.
// The item's photos and videos go first, so the question stays the last message.
func (h *Handlers) nextInboxItem(ctx context.Context, u identity.User) ([]Reply, error) {
	item, err := h.gtd.OldestInbox(ctx, u.ID)
	if errors.Is(err, gtd.ErrInboxEmpty) {
		return []Reply{{Text: i18n.T(u.Locale, i18n.InboxEmpty)}}, nil
	}
	if err != nil {
		return nil, err
	}
	return h.withMedia(ctx, u.ID, item.ID, ask(u, item, qActionable))
}

// ask renders a yes/no question about item.
func ask(u identity.User, item gtd.Item, q question) Reply {
	yes, no := i18n.T(u.Locale, i18n.Yes), i18n.T(u.Locale, i18n.No)
	if q == qDoItNow {
		yes, no = i18n.T(u.Locale, i18n.DoneButton), i18n.T(u.Locale, i18n.LaterButton)
	}
	data := func(answer string) string {
		return questionPrefix + string(q) + ":" + answer + ":" + encodeID(item.ID)
	}
	keyboard := [][]Button{{{Text: yes, Data: data(answerYes)}, {Text: no, Data: data(answerNo)}}}
	if q == qActionable {
		keyboard = append(keyboard, []Button{{Text: i18n.T(u.Locale, i18n.RetitleButton), Data: retitlePrefix + encodeID(item.ID)}})
	}
	return Reply{Text: itemText(item) + "\n\n" + i18n.T(u.Locale, questionText[q]), Keyboard: keyboard}
}

// askTitle asks for a shorter title of an Inbox item before it is clarified.
func (h *Handlers) askTitle(ctx context.Context, u identity.User, data string) (Response, error) {
	itemID, err := decodeID(strings.TrimPrefix(data, retitlePrefix))
	if err != nil {
		return Response{}, err
	}
	item, open, err := h.openInboxItem(ctx, u, itemID)
	if err != nil || !open {
		return alreadySorted(u, err)
	}
	return h.expectInput(ctx, u, item, Dialog{Step: stepTitle}, i18n.AskTitle)
}

// retitle gives the item the typed title and asks the first question again.
func (h *Handlers) retitle(ctx context.Context, u identity.User, item gtd.Item, title string) (Response, error) {
	if err := h.gtd.Retitle(ctx, u.ID, item.ID, title); err != nil {
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	item, err := h.gtd.Item(ctx, u.ID, item.ID)
	if err != nil {
		return Response{}, err
	}
	return send(ask(u, item, qActionable)), nil
}

// answerQuestion moves the flow one step on a button press.
func (h *Handlers) answerQuestion(ctx context.Context, u identity.User, data string) (Response, error) {
	parts := strings.Split(strings.TrimPrefix(data, questionPrefix), ":")
	if len(parts) != 3 || (parts[1] != answerYes && parts[1] != answerNo) {
		return Response{}, fmt.Errorf("bad question callback %q", data)
	}
	q, yes := question(parts[0]), parts[1] == answerYes
	if _, known := questionText[q]; !known {
		return Response{}, fmt.Errorf("unknown question in callback %q", data)
	}
	itemID, err := decodeID(parts[2])
	if err != nil {
		return Response{}, err
	}

	// A button press abandons any free-text dialog (e.g. an unanswered "who?" for another item).
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	item, open, err := h.openInboxItem(ctx, u, itemID)
	if err != nil || !open {
		return alreadySorted(u, err)
	}

	replace := func(r Reply) (Response, error) { return Response{Replace: &r}, nil }
	switch {
	case q == qActionable && yes:
		return replace(ask(u, item, qMine))
	case q == qActionable:
		return replace(ask(u, item, qUseful))
	case q == qUseful && yes:
		return h.decide(ctx, u, item, gtd.Note{}, i18n.DestNotes, true)
	case q == qUseful:
		return h.decide(ctx, u, item, gtd.Trash{}, i18n.DestTrash, true)
	case q == qMine && yes:
		return replace(ask(u, item, qNow))
	case q == qMine:
		return h.expectInput(ctx, u, item, Dialog{Step: stepWaitingFor}, i18n.AskWaitingFor)
	case q == qNow && yes:
		return replace(ask(u, item, qSingleStep))
	case q == qNow:
		return replace(ask(u, item, qFixedDate))
	case q == qFixedDate && yes:
		return h.expectInput(ctx, u, item, Dialog{Step: stepDate}, i18n.AskDate)
	case q == qFixedDate:
		return h.decide(ctx, u, item, gtd.Someday{}, i18n.DestSomeday, true)
	case q == qSingleStep && yes:
		return replace(ask(u, item, qTwoMinutes))
	case q == qSingleStep:
		return h.expectInput(ctx, u, item, Dialog{Step: stepOutcome}, i18n.AskOutcome)
	case q == qTwoMinutes && yes:
		return replace(ask(u, item, qDoItNow))
	case q == qDoItNow && yes:
		return h.decide(ctx, u, item, gtd.DoneNow{}, i18n.DestDone, true)
	default: // two minutes: no; do it now: later
		r, err := h.contextChoice(ctx, u, item)
		if err != nil {
			return Response{}, err
		}
		return replace(r)
	}
}

// chooseContext finishes a next action, or a project when the dialog is collecting one.
// A context deleted meanwhile asks for the context again, keeping the project's answers.
func (h *Handlers) chooseContext(ctx context.Context, u identity.User, data string) (Response, error) {
	contextCode, itemCode, ok := strings.Cut(strings.TrimPrefix(data, contextPrefix), ":")
	if !ok {
		return Response{}, fmt.Errorf("bad context callback %q", data)
	}
	contextID, err := decodeID(contextCode)
	if err != nil {
		return Response{}, err
	}
	itemID, err := decodeID(itemCode)
	if err != nil {
		return Response{}, err
	}

	d, err := h.dialogs.Load(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	item, open, err := h.openInboxItem(ctx, u, itemID)
	if err != nil {
		return Response{}, err
	}
	if !open {
		return alreadySorted(u, h.dialogs.Clear(ctx, u.ID))
	}

	decision, dest := gtd.Decision(gtd.Next{ContextID: contextID}), i18n.DestNext
	if d.Step == stepProjectContext && d.ItemID == itemID {
		decision = gtd.Project{Outcome: d.Outcome, Plan: d.Plan, FirstStep: d.FirstStep, FirstContextID: contextID}
		dest = i18n.DestProject
	}
	resp, err := h.decide(ctx, u, item, decision, dest, true)
	if errors.Is(err, gtd.ErrContextNotFound) { // deleted meanwhile: choose again, the answers so far are kept
		r, err := h.contextChoice(ctx, u, item)
		if err != nil {
			return Response{}, err
		}
		return Response{Replace: &r}, nil
	}
	if err != nil {
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	return resp, nil
}

// expectInput asks for a free-text answer about item and remembers what is expected.
func (h *Handlers) expectInput(ctx context.Context, u identity.User, item gtd.Item, d Dialog, prompt i18n.Key) (Response, error) {
	d.ItemID = item.ID
	if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
		return Response{}, err
	}
	// The pressed question keeps just the item; the prompt is a new message,
	// because only a sent message can carry ForceReply.
	r := Reply{Text: shown(item.Content)}
	return Response{Replace: &r, Send: []Reply{promptFor(u, prompt)}}, nil
}

// promptFor is a free-text question; replies to it answer the dialog.
func promptFor(u identity.User, k i18n.Key) Reply {
	return Reply{Text: i18n.T(u.Locale, k), Prompt: true}
}

// answerInput handles the free-text answer the dialog is waiting for.
func (h *Handlers) answerInput(ctx context.Context, u identity.User, d Dialog, text string) (Response, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return send(promptFor(u, i18n.EmptyAnswer)), nil
	}
	switch d.Step {
	case stepNewContext, stepRenameContext:
		return h.answerContextName(ctx, u, d, text)
	case stepTimezone:
		return h.answerTimezone(ctx, u, text)
	case stepDailyTime:
		return h.answerRitualTime(ctx, u, dailyRitual, text)
	case stepWeeklyTime:
		return h.answerRitualTime(ctx, u, weeklyRitual, text)
	case stepMorningTime:
		return h.answerRitualTime(ctx, u, morningRitual, text)
	case stepEveningTime:
		return h.answerRitualTime(ctx, u, eveningRitual, text)
	case stepReviewStep, stepReviewContext:
		return h.answerProjectStep(ctx, u, d, text)
	}
	item, open, err := h.openInboxItem(ctx, u, d.ItemID)
	if err != nil || !open {
		if clearErr := h.dialogs.Clear(ctx, u.ID); clearErr != nil {
			return Response{}, clearErr
		}
		return alreadySorted(u, err)
	}

	switch d.Step {
	case stepWaitingFor, stepWaitingChoice: // another reply to "who?" replaces the name
		return h.answerWaitingFor(ctx, u, d, item, text)
	case stepWaitingDate:
		return h.answerExpectedDate(ctx, u, d, item, text)
	case stepTitle:
		return h.retitle(ctx, u, item, text)
	case stepDate:
		loc, err := time.LoadLocation(u.Timezone)
		if err != nil {
			return Response{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
		}
		date, rule := splitRecurrence(text)
		dueAt, allDay, err := parseDue(date, h.now(), loc)
		switch {
		case errors.Is(err, errBadDate):
			return send(promptFor(u, i18n.BadDate)), nil
		case errors.Is(err, errPastDate):
			return send(promptFor(u, i18n.PastDate)), nil
		case err != nil:
			return Response{}, err
		}
		return h.finishInput(ctx, u, item, gtd.Calendar{DueAt: dueAt, AllDay: allDay, Recurrence: rule}, i18n.DestCalendar)
	case stepOutcome:
		d.Outcome, d.Step = text, stepPlan
		return h.saveAndAsk(ctx, u, d, i18n.AskPlan)
	case stepPlan:
		if text == i18n.SkipAnswer {
			text = ""
		}
		d.Plan, d.Step = text, stepFirstStep
		return h.saveAndAsk(ctx, u, d, i18n.AskFirstStep)
	case stepFirstStep:
		d.FirstStep, d.Step = text, stepProjectContext
		if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
			return Response{}, err
		}
		fallthrough
	case stepProjectContext: // a reply instead of a context button: show the buttons again
		r, err := h.contextChoice(ctx, u, item)
		if err != nil {
			return Response{}, err
		}
		return send(r), nil
	default:
		return Response{}, fmt.Errorf("unknown dialog step %q", d.Step)
	}
}

func (h *Handlers) saveAndAsk(ctx context.Context, u identity.User, d Dialog, prompt i18n.Key) (Response, error) {
	if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
		return Response{}, err
	}
	return send(promptFor(u, prompt)), nil
}

func splitRecurrence(text string) (string, string) {
	date, suffix, _ := strings.Cut(text, ",")
	switch strings.ToLower(strings.TrimSpace(suffix)) {
	case "каждый день", "ежедневно", "daily":
		return date, "daily"
	case "каждую неделю", "еженедельно", "weekly":
		return date, "weekly"
	case "каждый месяц", "ежемесячно", "monthly":
		return date, "monthly"
	}
	return text, ""
}

// finishInput applies a decision reached through a free-text answer.
func (h *Handlers) finishInput(ctx context.Context, u identity.User, item gtd.Item, decision gtd.Decision, dest i18n.Key) (Response, error) {
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	return h.decide(ctx, u, item, decision, dest, false)
}

// decide applies the decision, reports where the item went and moves on to the next item.
// fromButton: replace the message with the pressed button instead of sending a new one.
func (h *Handlers) decide(ctx context.Context, u identity.User, item gtd.Item, decision gtd.Decision, dest i18n.Key, fromButton bool) (Response, error) {
	err := h.gtd.Clarify(ctx, u.ID, item.ID, decision)
	if errors.Is(err, gtd.ErrNotInInbox) {
		return alreadySorted(u, nil)
	}
	if err != nil {
		return Response{}, err
	}
	destination := i18n.T(u.Locale, dest)
	if c, ok := decision.(gtd.Calendar); ok && c.Recurrence != "" {
		destination += " · ↻ " + recurrenceLabel(u.Locale, c.Recurrence)
	}
	moved := Reply{Text: fmt.Sprintf(i18n.T(u.Locale, i18n.Moved), shown(item.Content), destination)}
	next, err := h.nextInboxItem(ctx, u)
	if err != nil {
		return Response{}, err
	}
	if fromButton {
		return Response{Replace: &moved, Send: next}, nil
	}
	return send(append([]Reply{moved}, next...)...), nil
}

// contextChoice asks to pick a context for item, two buttons per row.
func (h *Handlers) contextChoice(ctx context.Context, u identity.User, item gtd.Item) (Reply, error) {
	contexts, err := h.gtd.Contexts(ctx, u.ID)
	if err != nil {
		return Reply{}, err
	}
	var rows [][]Button
	for i, c := range contexts {
		if i%2 == 0 {
			rows = append(rows, nil)
		}
		btn := Button{Text: c.Name, Data: contextPrefix + encodeID(c.ID) + ":" + encodeID(item.ID)}
		rows[len(rows)-1] = append(rows[len(rows)-1], btn)
	}
	return Reply{Text: itemText(item) + "\n\n" + i18n.T(u.Locale, i18n.AskContext), Keyboard: rows}, nil
}

// openInboxItem loads the item and reports whether it is still waiting to be clarified.
func (h *Handlers) openInboxItem(ctx context.Context, u identity.User, itemID uuid.UUID) (gtd.Item, bool, error) {
	item, err := h.gtd.Item(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotFound) {
		return gtd.Item{}, false, nil
	}
	if err != nil {
		return gtd.Item{}, false, err
	}
	return item, item.List == gtd.ListInbox && !item.Done, nil
}

// alreadySorted answers a stale button or dialog, or passes err through.
func alreadySorted(u identity.User, err error) (Response, error) {
	if err != nil {
		return Response{}, err
	}
	r := Reply{Text: i18n.T(u.Locale, i18n.AlreadySorted)}
	return Response{Replace: &r}, nil
}

// shown quotes item content in clarify messages, shortened if long.
func shown(content string) string { return shorten(content, maxShownContent) }

// shorten cuts s to at most n runes, marking the cut with "…".
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
