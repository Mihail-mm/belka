package telegram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// Weekly review with /review: a walk through the lists, one step after another.
// Callback data:
//
//	"rvs"                                 start a review (the weekly nudge's button)
//	"rv:<review>:<step>:<n>"              show the step at its n-th entry (from 0)
//	"rv:<review>:<step>:<n>:<act>:<id>"   act on the n-th entry, then show the step again
//	"rx:<context>:<prompt>"              add the typed next step to the project in that context
//
// <review> is the review's ID, chosen when it starts; finishing records the review with
// this ID. Once it is recorded, the review's buttons change nothing and show its end:
// it may go on in two messages (a project is shown again after its next step is added).
//
// A next step once typed is kept: its context button adds it even if the review is finished
// meanwhile, once however often it is pressed, and asks again if the context was deleted.
//
// Steps and their acts: "i" inbox, "c" calendar (n is its page), "w" waiting ("d" received),
// "p" projects ("a" ask for a next step, "c" complete the project), "s" someday ("a" back to the inbox, "t" trash),
// "f" finish (records the review). A list step past its last entry moves on to the
// next step, so empty lists are skipped.
const reviewPrefix = "rv:"

type reviewStep string

const (
	reviewInbox    reviewStep = "i"
	reviewCalendar reviewStep = "c"
	reviewWaiting  reviewStep = "w"
	reviewProjects reviewStep = "p"
	reviewSomeday  reviewStep = "s"
	reviewFinish   reviewStep = "f"
)

// reviewSteps are the numbered steps, in order; reviewFinish follows them.
var reviewSteps = []reviewStep{reviewInbox, reviewCalendar, reviewWaiting, reviewProjects, reviewSomeday}

var reviewTitles = map[reviewStep]i18n.Key{
	reviewInbox:    i18n.DestInbox,
	reviewCalendar: i18n.DestCalendar,
	reviewWaiting:  i18n.DestWaiting,
	reviewProjects: i18n.DestProject,
	reviewSomeday:  i18n.DestSomeday,
}

// reviewStartData is the weekly nudge's button: it starts a review.
const reviewStartData = "rvs"

// reviewStepContextPrefix is the context button of a project's next step typed during a review.
const reviewStepContextPrefix = "rx:"

// reviewSession is one review: every button carries its ID.
type reviewSession struct{ id uuid.UUID }

func (s reviewSession) data(step reviewStep, n int, act ...string) string {
	return reviewPrefix + strings.Join(append([]string{encodeID(s.id), string(step), strconv.Itoa(n)}, act...), ":")
}

// reviewHorizon is how far ahead the calendar step looks; it pages through the items like /calendar.
const reviewHorizon = 14 * 24 * time.Hour

// nextStep returns the step after s.
func nextStep(s reviewStep) reviewStep {
	if i := slices.Index(reviewSteps, s); i+1 < len(reviewSteps) {
		return reviewSteps[i+1]
	}
	return reviewFinish
}

// Review starts the weekly review.
func (h *Handlers) Review(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	r, err := h.startReview(ctx, u)
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

// startReview opens a new review at its first step.
func (h *Handlers) startReview(ctx context.Context, u identity.User) (Reply, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Reply{}, err
	}
	return h.reviewView(ctx, u, reviewSession{id: id}, reviewInbox, 0, "")
}

// review handles the buttons of the weekly review.
func (h *Handlers) review(ctx context.Context, u identity.User, data string) (Response, error) {
	if data == reviewStartData {
		r, err := h.startReview(ctx, u)
		if err != nil {
			return Response{}, err
		}
		return Response{Replace: &r}, nil
	}
	parts := strings.Split(strings.TrimPrefix(data, reviewPrefix), ":")
	if len(parts) != 3 && len(parts) != 5 {
		return Response{}, fmt.Errorf("bad review callback %q", data)
	}
	reviewID, err := decodeID(parts[0])
	if err != nil {
		return Response{}, err
	}
	s := reviewSession{id: reviewID}
	step := reviewStep(parts[1])
	if step != reviewFinish && !slices.Contains(reviewSteps, step) {
		return Response{}, fmt.Errorf("unknown review step in %q", data)
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil || n < 0 {
		return Response{}, fmt.Errorf("bad review position in %q", data)
	}
	finished, err := h.gtd.ReviewFinished(ctx, u.ID, s.id)
	if err != nil {
		return Response{}, err
	}
	if finished {
		return h.reviewEnded(ctx, u)
	}

	notice := ""
	if len(parts) == 5 {
		id, err := decodeID(parts[4])
		if err != nil {
			return Response{}, err
		}
		switch act := parts[3]; {
		case step == reviewWaiting && act == "d":
			notice, err = h.completeItem(ctx, u, id)
		case step == reviewProjects && act == "a":
			stepID, err := uuid.NewV7()
			if err != nil {
				return Response{}, err
			}
			d := Dialog{Step: stepReviewStep, ProjectID: id, Position: n, ReviewID: s.id, StepID: stepID}
			if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
				return Response{}, err
			}
			return send(promptFor(u, i18n.AskProjectStep)), nil
		case step == reviewProjects && act == "c":
			notice, err = h.completeProject(ctx, u, id)
		case step == reviewSomeday && (act == "a" || act == "t"):
			to, dest := gtd.ListInbox, i18n.DestInbox
			if act == "t" {
				to, dest = gtd.ListTrash, i18n.DestTrash
			}
			notice, err = h.reconsider(ctx, u, id, to, dest)
		default:
			return Response{}, fmt.Errorf("unknown review act in %q", data)
		}
		if err != nil {
			return Response{}, err
		}
	}
	r, err := h.reviewView(ctx, u, s, step, n, notice)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// reviewView renders the step at its n-th entry, with notice (the result of an act) on top.
func (h *Handlers) reviewView(ctx context.Context, u identity.User, s reviewSession, step reviewStep, n int, notice string) (Reply, error) {
	var (
		r       Reply
		skipped bool
		err     error
	)
	switch step {
	case reviewInbox:
		r, err = h.reviewInbox(ctx, u, s)
	case reviewCalendar:
		r, err = h.reviewCalendar(ctx, u, s, n)
	case reviewWaiting:
		r, skipped, err = h.reviewWaiting(ctx, u, s, n)
	case reviewProjects:
		r, skipped, err = h.reviewProjects(ctx, u, s, n)
	case reviewSomeday:
		r, skipped, err = h.reviewSomeday(ctx, u, s, n)
	case reviewFinish:
		r, err = h.finishReview(ctx, u, s)
	}
	if err != nil {
		return Reply{}, err
	}
	if skipped {
		return h.reviewView(ctx, u, s, nextStep(step), 0, notice)
	}
	if step != reviewFinish {
		header := fmt.Sprintf(i18n.T(u.Locale, i18n.ReviewHeader),
			slices.Index(reviewSteps, step)+1, len(reviewSteps), i18n.T(u.Locale, reviewTitles[step]))
		r.Text = header + "\n\n" + r.Text
	}
	if notice != "" {
		r.Text = notice + "\n\n" + r.Text
	}
	return r, nil
}

func (h *Handlers) reviewInbox(ctx context.Context, u identity.User, s reviewSession) (Reply, error) {
	last, reviewed, err := h.gtd.LastReview(ctx, u.ID)
	if err != nil {
		return Reply{}, err
	}
	count, err := h.gtd.Count(ctx, u.ID, gtd.ListInbox)
	if err != nil {
		return Reply{}, err
	}
	text := i18n.T(u.Locale, i18n.ReviewFirst)
	if reviewed {
		loc, err := time.LoadLocation(u.Timezone)
		if err != nil {
			return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
		}
		text = fmt.Sprintf(i18n.T(u.Locale, i18n.ReviewLast), formatDate(last, false, h.now(), loc))
	}
	next := []Button{{Text: i18n.T(u.Locale, i18n.NextButton), Data: s.data(reviewCalendar, 0)}}
	if count == 0 {
		return Reply{Text: text + "\n" + i18n.T(u.Locale, i18n.ReviewInboxEmpty), Keyboard: [][]Button{next}}, nil
	}
	return Reply{
		Text: text + "\n" + fmt.Sprintf(i18n.T(u.Locale, i18n.ReviewInbox), count),
		Keyboard: [][]Button{
			{{Text: i18n.T(u.Locale, i18n.ProcessButton), Data: processInboxData}},
			next,
		},
	}, nil
}

// reviewCalendar shows page n of the calendar items up to reviewHorizon ahead, overdue ones first.
func (h *Handlers) reviewCalendar(ctx context.Context, u identity.User, s reviewSession, n int) (Reply, error) {
	now := h.now()
	entries, more, err := h.gtd.CalendarUntil(ctx, u.ID, now.Add(reviewHorizon), n, pageSize)
	if err != nil {
		return Reply{}, err
	}
	if len(entries) == 0 && n > 0 { // the page emptied meanwhile
		return h.reviewCalendar(ctx, u, s, n-1)
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		lines = append(lines, entryLine(u, viewCalendar, e, now, loc))
	}
	text := i18n.T(u.Locale, i18n.ReviewCalendarNone)
	if len(lines) > 0 {
		text = strings.Join(lines, "\n") + "\n\n" + i18n.T(u.Locale, i18n.ReviewCalendar)
	}
	var keyboard [][]Button
	var pages []Button
	if n > 0 {
		pages = append(pages, Button{Text: "◀", Data: s.data(reviewCalendar, n-1)})
	}
	if more {
		pages = append(pages, Button{Text: "▶", Data: s.data(reviewCalendar, n+1)})
	}
	if len(pages) > 0 {
		keyboard = append(keyboard, pages)
	}
	keyboard = append(keyboard, []Button{{Text: i18n.T(u.Locale, i18n.NextButton), Data: s.data(reviewWaiting, 0)}})
	return Reply{Text: text, Keyboard: keyboard}, nil
}

// reviewEntry returns the n-th open entry of list and the list's size; ok is false past the end.
func (h *Handlers) reviewEntry(ctx context.Context, u identity.User, list gtd.List, n int) (e gtd.Entry, total int, ok bool, err error) {
	total, err = h.gtd.Count(ctx, u.ID, list)
	if err != nil || n >= total {
		return gtd.Entry{}, 0, false, err
	}
	entries, _, err := h.gtd.ListPage(ctx, u.ID, list, n, 1)
	if err != nil || len(entries) == 0 {
		return gtd.Entry{}, 0, false, err
	}
	return entries[0], total, true, nil
}

func position(u identity.User, n, total int) string {
	return fmt.Sprintf(i18n.T(u.Locale, i18n.ReviewPosition), n+1, total)
}

func (h *Handlers) reviewWaiting(ctx context.Context, u identity.User, s reviewSession, n int) (Reply, bool, error) {
	e, total, ok, err := h.reviewEntry(ctx, u, gtd.ListWaiting, n)
	if err != nil || !ok {
		return Reply{}, true, err
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, false, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	text := position(u, n, total) + " " + entryLine(u, viewWaiting, e, h.now(), loc) + "\n\n" +
		i18n.T(u.Locale, i18n.ReviewWaiting)
	return Reply{Text: text, Keyboard: [][]Button{
		{
			{Text: i18n.T(u.Locale, i18n.ReceivedButton), Data: s.data(reviewWaiting, n, "d", encodeID(e.ID))},
			{Text: i18n.T(u.Locale, i18n.KeepWaitingButton), Data: s.data(reviewWaiting, n+1)},
		},
		{{Text: i18n.T(u.Locale, i18n.SkipStepButton), Data: s.data(reviewProjects, 0)}},
	}}, false, nil
}

func (h *Handlers) reviewProjects(ctx context.Context, u identity.User, s reviewSession, n int) (Reply, bool, error) {
	total, err := h.gtd.ActiveProjectCount(ctx, u.ID)
	if err != nil || n >= total {
		return Reply{}, true, err
	}
	projects, _, err := h.gtd.ActiveProjects(ctx, u.ID, n, 1)
	if err != nil || len(projects) == 0 {
		return Reply{}, true, err
	}
	p := projects[0]
	text := position(u, n, total) + " " + shorten(p.Title, maxListedContent) + "\n\n"
	var keyboard [][]Button
	if p.NextActions == 0 {
		text += i18n.T(u.Locale, i18n.ReviewStuck)
		keyboard = append(keyboard, []Button{{Text: i18n.T(u.Locale, i18n.AddStepButton), Data: s.data(reviewProjects, n, "a", encodeID(p.ID))}})
	} else {
		text += fmt.Sprintf(i18n.T(u.Locale, i18n.ReviewSteps), p.NextActions)
	}
	keyboard = append(keyboard,
		[]Button{
			{Text: i18n.T(u.Locale, i18n.ProjectDoneButton), Data: s.data(reviewProjects, n, "c", encodeID(p.ID))},
			{Text: i18n.T(u.Locale, i18n.NextButton), Data: s.data(reviewProjects, n+1)},
		},
		[]Button{{Text: i18n.T(u.Locale, i18n.SkipStepButton), Data: s.data(reviewSomeday, 0)}},
	)
	return Reply{Text: text, Keyboard: keyboard}, false, nil
}

func (h *Handlers) reviewSomeday(ctx context.Context, u identity.User, s reviewSession, n int) (Reply, bool, error) {
	e, total, ok, err := h.reviewEntry(ctx, u, gtd.ListSomeday, n)
	if err != nil || !ok {
		return Reply{}, true, err
	}
	text := position(u, n, total) + " " + shorten(e.Content, maxListedContent) + "\n\n" + i18n.T(u.Locale, i18n.ReviewSomeday)
	return Reply{Text: text, Keyboard: [][]Button{
		{
			{Text: i18n.T(u.Locale, i18n.StartButton), Data: s.data(reviewSomeday, n, "a", encodeID(e.ID))},
			{Text: i18n.T(u.Locale, i18n.TrashButton), Data: s.data(reviewSomeday, n, "t", encodeID(e.ID))},
			{Text: i18n.T(u.Locale, i18n.KeepButton), Data: s.data(reviewSomeday, n+1)},
		},
		{{Text: i18n.T(u.Locale, i18n.SkipStepButton), Data: s.data(reviewFinish, 0)}},
	}}, false, nil
}

// finishReview records the review (once) and shows its end.
func (h *Handlers) finishReview(ctx context.Context, u identity.User, s reviewSession) (Reply, error) {
	if err := h.gtd.CompleteReview(ctx, u.ID, s.id); err != nil {
		return Reply{}, err
	}
	return h.reviewEnd(ctx, u)
}

// reviewEnded answers a button of a finished review: it shows the end, changing nothing.
func (h *Handlers) reviewEnded(ctx context.Context, u identity.User) (Response, error) {
	r, err := h.reviewEnd(ctx, u)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// reviewEnd says the review is done and what is left in the Inbox.
func (h *Handlers) reviewEnd(ctx context.Context, u identity.User) (Reply, error) {
	count, err := h.gtd.Count(ctx, u.ID, gtd.ListInbox)
	if err != nil {
		return Reply{}, err
	}
	text := i18n.T(u.Locale, i18n.ReviewDone)
	if count > 0 {
		text += "\n" + fmt.Sprintf(i18n.T(u.Locale, i18n.ReviewDoneInbox), count)
	}
	return Reply{Text: text}, nil
}

// completeProject returns the notice of completing a project; "" if it is no longer active.
func (h *Handlers) completeProject(ctx context.Context, u identity.User, projectID uuid.UUID) (string, error) {
	switch err := h.gtd.CompleteProject(ctx, u.ID, projectID); {
	case err == nil:
		return i18n.T(u.Locale, i18n.ProjectDone), nil
	case errors.Is(err, gtd.ErrProjectHasOpenItems):
		return i18n.T(u.Locale, i18n.ProjectHasOpen), nil
	case errors.Is(err, gtd.ErrProjectNotFound):
		return "", nil
	default:
		return "", err
	}
}

// reconsider moves a Someday/Maybe item and returns the notice; "" if it was moved already.
func (h *Handlers) reconsider(ctx context.Context, u identity.User, itemID uuid.UUID, to gtd.List, dest i18n.Key) (string, error) {
	item, err := h.gtd.Item(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	err = h.gtd.ReconsiderSomeday(ctx, u.ID, itemID, to)
	if errors.Is(err, gtd.ErrNotOpen) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(i18n.T(u.Locale, i18n.Moved), shorten(item.Content, maxListedContent), i18n.T(u.Locale, dest)), nil
}

// answerProjectStep takes the typed next step of a project and asks for its context.
// Another reply to the same question replaces the step.
func (h *Handlers) answerProjectStep(ctx context.Context, u identity.User, d Dialog, text string) (Response, error) {
	promptID, err := uuid.NewV7()
	if err != nil {
		return Response{}, err
	}
	d.ContextPromptID = promptID
	r, err := h.stepContextChoice(ctx, u, d.ContextPromptID)
	if err != nil {
		return Response{}, err
	}
	d.Action, d.Step = text, stepReviewContext
	if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
		return Response{}, err
	}
	return send(r), nil
}

// stepContextChoice asks for the context of a project's typed next step.
func (h *Handlers) stepContextChoice(ctx context.Context, u identity.User, promptID uuid.UUID) (Reply, error) {
	contexts, err := h.gtd.Contexts(ctx, u.ID)
	if err != nil {
		return Reply{}, err
	}
	rows := make([][]Button, 0, len(contexts))
	for _, c := range contexts {
		rows = append(rows, []Button{{Text: c.Name, Data: reviewStepContextPrefix + encodeID(c.ID) + ":" + encodeID(promptID)}})
	}
	return Reply{Text: i18n.T(u.Locale, i18n.AskContext), Keyboard: rows}, nil
}

// addProjectStep adds the typed step in the chosen context and shows the project again,
// or the review's end if the review was finished meanwhile.
func (h *Handlers) addProjectStep(ctx context.Context, u identity.User, data string) (Response, error) {
	contextCode, promptCode, ok := strings.Cut(strings.TrimPrefix(data, reviewStepContextPrefix), ":")
	if !ok {
		return Response{}, fmt.Errorf("bad step context callback %q", data)
	}
	contextID, err := decodeID(contextCode)
	if err != nil {
		return Response{}, err
	}
	promptID, err := decodeID(promptCode)
	if err != nil {
		return Response{}, err
	}
	d, err := h.dialogs.Load(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	if d.Step != stepReviewContext || d.ContextPromptID != promptID || promptID == uuid.Nil {
		// A stale button: the dialog ended or a later reply replaced this prompt.
		return alreadySorted(u, nil)
	}
	err = h.gtd.AddProjectStep(ctx, u.ID, d.ProjectID, d.StepID, d.Action, contextID)
	switch {
	case errors.Is(err, gtd.ErrContextNotFound): // deleted meanwhile: the step is kept, choose again
		r, err := h.stepContextChoice(ctx, u, d.ContextPromptID)
		if err != nil {
			return Response{}, err
		}
		return Response{Replace: &r}, nil
	case errors.Is(err, gtd.ErrProjectNotFound): // done or gone: nothing to add the step to
		return alreadySorted(u, h.dialogs.Clear(ctx, u.ID))
	case err != nil:
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	finished, err := h.gtd.ReviewFinished(ctx, u.ID, d.ReviewID)
	if err != nil {
		return Response{}, err
	}
	step, n := reviewProjects, d.Position
	if finished {
		step, n = reviewFinish, 0
	}
	notice := fmt.Sprintf(i18n.T(u.Locale, i18n.StepAdded), shorten(d.Action, maxListedContent))
	r, err := h.reviewView(ctx, u, reviewSession{id: d.ReviewID}, step, n, notice)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}
