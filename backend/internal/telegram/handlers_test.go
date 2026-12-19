package telegram

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
	"github.com/Mihail-mm/belka/backend/internal/settings"
)

// ---- fakes ----

type fakeIdentity struct {
	users     map[int64]identity.User
	unblocked []uuid.UUID
}

func (f *fakeIdentity) Unblock(_ context.Context, userID uuid.UUID) error {
	f.unblocked = append(f.unblocked, userID)
	return nil
}

func (f *fakeIdentity) FindByTelegramID(_ context.Context, tg int64) (identity.User, error) {
	u, ok := f.users[tg]
	if !ok {
		return identity.User{}, identity.ErrNotFound
	}
	return u, nil
}

func (f *fakeIdentity) RegisterTelegram(_ context.Context, tg int64, l i18n.Locale) (identity.User, error) {
	if _, ok := f.users[tg]; ok {
		return identity.User{}, identity.ErrAlreadyRegistered
	}
	u := identity.User{ID: uuid.New(), Locale: l, Timezone: "Asia/Tbilisi"}
	f.users[tg] = u
	return u, nil
}

// fakeSettings changes users stored in fakeIdentity and keeps their ritual schedules.
type fakeSettings struct {
	ids      *fakeIdentity
	schedule map[uuid.UUID]rituals.Schedule // missing: the defaults
}

var defaultRituals = rituals.Schedule{
	DailyOn: true, DailyAt: rituals.Clock{Hour: 21},
	WeeklyOn: true, WeeklyDay: time.Sunday, WeeklyAt: rituals.Clock{Hour: 18},
	MorningOn: true, MorningAt: rituals.Clock{Hour: 8},
	EveningOn: true, EveningAt: rituals.Clock{Hour: 21},
}

func (f *fakeSettings) Rituals(_ context.Context, userID uuid.UUID) (rituals.Schedule, error) {
	if s, ok := f.schedule[userID]; ok {
		return s, nil
	}
	return defaultRituals, nil
}

func (f *fakeSettings) ChangeRituals(ctx context.Context, userID uuid.UUID, change func(*rituals.Schedule)) (rituals.Schedule, error) {
	s, err := f.Rituals(ctx, userID)
	if err != nil {
		return rituals.Schedule{}, err
	}
	change(&s)
	f.schedule[userID] = s
	return s, nil
}

func (f *fakeSettings) change(userID uuid.UUID, apply func(*identity.User)) error {
	for tg, u := range f.ids.users {
		if u.ID == userID {
			apply(&u)
			f.ids.users[tg] = u
			return nil
		}
	}
	return errors.New("no such user")
}

func (f *fakeSettings) SetLocale(_ context.Context, userID uuid.UUID, l i18n.Locale) error {
	return f.change(userID, func(u *identity.User) { u.Locale = l })
}

func (f *fakeSettings) SetTimezone(_ context.Context, userID uuid.UUID, tz string) error {
	if _, err := time.LoadLocation(tz); err != nil || tz == "" {
		return settings.ErrUnknownTimezone
	}
	return f.change(userID, func(u *identity.User) { u.Timezone = tz })
}

type fakeItem struct {
	gtd.Item
	entry   gtd.Entry // list fields (context, due date, ...) shown by ListPage
	created int
	// Captured media: photos and videos, the album and the caption question.
	media         []gtd.Media
	mediaGroupID  string
	captionPrompt int
}

// fakeGTD keeps items in memory and records clarify decisions.
type capturedVoice struct {
	userID    uuid.UUID
	fileID    string
	messageID int
}

type fakeGTD struct {
	pushPending bool // DeleteForever waits for a Google push
	items       map[uuid.UUID]*fakeItem
	contexts    []gtd.Context
	projects    []gtd.ProjectSummary
	decisions   map[uuid.UUID]gtd.Decision
	// contextsInUse are contexts with open next actions, which cannot be deleted.
	contextsInUse map[uuid.UUID]bool
	seq           int
	// Weekly review: steps added to projects and their IDs, finished reviews.
	projectSteps map[uuid.UUID][]string
	stepIDs      []uuid.UUID
	reviews      []time.Time
	reviewIDs    []uuid.UUID
	voices       []capturedVoice
	// The day plan and the time log.
	plan         map[string][]uuid.UUID // by day: the chosen next actions
	spent        map[uuid.UUID]time.Duration
	running      uuid.UUID // the item of the running timer; uuid.Nil if none
	runningSince time.Time
}

// put adds an item straight into a list; e carries its list fields.
func (f *fakeGTD) put(list gtd.List, content string, e gtd.Entry) uuid.UUID {
	f.seq++
	id := uuid.New()
	e.ID, e.Content = id, content
	f.items[id] = &fakeItem{Item: gtd.Item{ID: id, List: list, Content: content}, entry: e, created: f.seq}
	return id
}

// ListPage returns open items of list in creation order (the real ordering is tested against Postgres).
func (f *fakeGTD) ListPage(_ context.Context, _ uuid.UUID, list gtd.List, page, size int) ([]gtd.Entry, bool, error) {
	var open []*fakeItem
	for _, it := range f.items {
		if it.List == list && !it.Done {
			open = append(open, it)
		}
	}
	slices.SortFunc(open, func(a, b *fakeItem) int { return a.created - b.created })
	entries := make([]gtd.Entry, 0, len(open))
	for _, it := range open {
		entries = append(entries, it.entry)
	}
	entries, more := pageOf(entries, page, size)
	return entries, more, nil
}

// FilteredPage supports only what agendas ask: due (or expected) in [From, To).
func (f *fakeGTD) FilteredPage(ctx context.Context, userID uuid.UUID, list gtd.List, filter gtd.Filter, size int) ([]gtd.Entry, bool, error) {
	if filter.TimeBy != gtd.ByDue {
		return nil, false, fmt.Errorf("fake FilteredPage: time by %q", filter.TimeBy)
	}
	all, _, err := f.ListPage(ctx, userID, list, 0, len(f.items)+1)
	if err != nil {
		return nil, false, err
	}
	due := slices.DeleteFunc(all, func(e gtd.Entry) bool {
		at := e.DueAt
		if at.IsZero() {
			at = e.WaitingExpectedAt
		}
		return at.IsZero() || (!filter.From.IsZero() && at.Before(filter.From)) || (!filter.To.IsZero() && !at.Before(filter.To))
	})
	slices.SortStableFunc(due, func(a, b gtd.Entry) int { return a.DueAt.Compare(b.DueAt) })
	entries, more := pageOf(due, 0, size)
	return entries, more, nil
}

func (f *fakeGTD) Complete(_ context.Context, _ uuid.UUID, id uuid.UUID) error {
	it, ok := f.items[id]
	if !ok || it.Done || !slices.Contains([]gtd.List{gtd.ListNext, gtd.ListWaiting, gtd.ListCalendar}, it.List) {
		return gtd.ErrNotOpen
	}
	it.Done = true
	if f.running == id {
		f.running = uuid.Nil
	}
	return nil
}

func (f *fakeGTD) SetWaitingExpected(_ context.Context, _ uuid.UUID, id uuid.UUID, expectedAt time.Time) error {
	it, ok := f.items[id]
	if !ok || it.Done || it.List != gtd.ListWaiting {
		return gtd.ErrNotOpen
	}
	it.entry.WaitingExpectedAt = expectedAt
	return nil
}

func (f *fakeGTD) ActiveProjects(_ context.Context, _ uuid.UUID, page, size int) ([]gtd.ProjectSummary, bool, error) {
	projects, more := pageOf(f.projects, page, size)
	return projects, more, nil
}

func (f *fakeGTD) Context(_ context.Context, _ uuid.UUID, id uuid.UUID) (gtd.Context, error) {
	for _, c := range f.contexts {
		if c.ID == id {
			return c, nil
		}
	}
	return gtd.Context{}, gtd.ErrContextNotFound
}

// checkName mimics the name rules of gtd.Service: trimmed, non-empty, unique case-insensitively.
func (f *fakeGTD) checkName(id uuid.UUID, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", gtd.ErrContextName
	}
	for _, c := range f.contexts {
		if c.ID != id && strings.EqualFold(c.Name, name) {
			return "", gtd.ErrContextNameTaken
		}
	}
	return name, nil
}

func (f *fakeGTD) AddContext(_ context.Context, _ uuid.UUID, name string) (gtd.Context, error) {
	name, err := f.checkName(uuid.Nil, name)
	if err != nil {
		return gtd.Context{}, err
	}
	if len(f.contexts) >= gtd.MaxContexts {
		return gtd.Context{}, gtd.ErrTooManyContexts
	}
	c := gtd.Context{ID: uuid.New(), Name: name}
	f.contexts = append(f.contexts, c)
	return c, nil
}

func (f *fakeGTD) RenameContext(_ context.Context, _ uuid.UUID, id uuid.UUID, name string) error {
	name, err := f.checkName(id, name)
	if err != nil {
		return err
	}
	for i := range f.contexts {
		if f.contexts[i].ID == id {
			f.contexts[i].Name = name
			return nil
		}
	}
	return gtd.ErrContextNotFound
}

func (f *fakeGTD) DeleteContext(_ context.Context, _ uuid.UUID, id uuid.UUID) error {
	i := slices.IndexFunc(f.contexts, func(c gtd.Context) bool { return c.ID == id })
	switch {
	case i < 0:
		return gtd.ErrContextNotFound
	case f.contextsInUse[id]:
		return gtd.ErrContextInUse
	case len(f.contexts) == 1:
		return gtd.ErrLastContext
	}
	f.contexts = slices.Delete(f.contexts, i, i+1)
	return nil
}

// CalendarUntil returns open calendar items due by until in creation order (the real one sorts by date).
func (f *fakeGTD) CalendarUntil(ctx context.Context, userID uuid.UUID, until time.Time, page, size int) ([]gtd.Entry, bool, error) {
	all, _, err := f.ListPage(ctx, userID, gtd.ListCalendar, 0, len(f.items)+1)
	if err != nil {
		return nil, false, err
	}
	due := slices.DeleteFunc(all, func(e gtd.Entry) bool { return e.DueAt.After(until) })
	entries, more := pageOf(due, page, size)
	return entries, more, nil
}

func (f *fakeGTD) Count(_ context.Context, _ uuid.UUID, list gtd.List) (int, error) {
	n := 0
	for _, it := range f.items {
		if it.List == list && !it.Done {
			n++
		}
	}
	return n, nil
}

func (f *fakeGTD) ActiveProjectCount(context.Context, uuid.UUID) (int, error) {
	return len(f.projects), nil
}

func (f *fakeGTD) project(id uuid.UUID) (int, error) {
	i := slices.IndexFunc(f.projects, func(p gtd.ProjectSummary) bool { return p.ID == id })
	if i < 0 {
		return 0, gtd.ErrProjectNotFound
	}
	return i, nil
}

func (f *fakeGTD) AddProjectStep(_ context.Context, _ uuid.UUID, projectID, stepID uuid.UUID, content string, contextID uuid.UUID) error {
	i, err := f.project(projectID)
	if err != nil {
		return err
	}
	if slices.Contains(f.stepIDs, stepID) {
		return nil
	}
	if !slices.ContainsFunc(f.contexts, func(c gtd.Context) bool { return c.ID == contextID }) {
		return gtd.ErrContextNotFound
	}
	f.projects[i].NextActions++
	f.projectSteps[projectID] = append(f.projectSteps[projectID], content)
	f.stepIDs = append(f.stepIDs, stepID)
	return nil
}

func (f *fakeGTD) CompleteProject(_ context.Context, _ uuid.UUID, projectID uuid.UUID) error {
	i, err := f.project(projectID)
	if err != nil {
		return err
	}
	if f.projects[i].NextActions > 0 {
		return gtd.ErrProjectHasOpenItems
	}
	f.projects = slices.Delete(f.projects, i, i+1)
	return nil
}

func (f *fakeGTD) ReconsiderSomeday(_ context.Context, _ uuid.UUID, id uuid.UUID, to gtd.List) error {
	it, ok := f.items[id]
	if !ok || it.List != gtd.ListSomeday || it.Done {
		return gtd.ErrNotOpen
	}
	it.List = to
	return nil
}

// CompleteReview records the review with reviewID unless it is recorded already.
func (f *fakeGTD) CompleteReview(_ context.Context, _, reviewID uuid.UUID) error {
	if !slices.Contains(f.reviewIDs, reviewID) {
		f.reviewIDs = append(f.reviewIDs, reviewID)
		f.reviews = append(f.reviews, time.Now())
	}
	return nil
}

func (f *fakeGTD) ReviewFinished(_ context.Context, _, reviewID uuid.UUID) (bool, error) {
	return slices.Contains(f.reviewIDs, reviewID), nil
}

func (f *fakeGTD) LastReview(context.Context, uuid.UUID) (time.Time, bool, error) {
	if len(f.reviews) == 0 {
		return time.Time{}, false, nil
	}
	return f.reviews[len(f.reviews)-1], true, nil
}

func pageOf[T any](all []T, page, size int) ([]T, bool) {
	from := min(page*size, len(all))
	to := min(from+size, len(all))
	return all[from:to], to < len(all)
}

func newFakeGTD() *fakeGTD {
	return &fakeGTD{
		items:        map[uuid.UUID]*fakeItem{},
		contexts:     []gtd.Context{{ID: uuid.New(), Name: "Home"}, {ID: uuid.New(), Name: "Calls"}, {ID: uuid.New(), Name: "Work"}},
		decisions:    map[uuid.UUID]gtd.Decision{},
		projectSteps: map[uuid.UUID][]string{},
		plan:         map[string][]uuid.UUID{},
		spent:        map[uuid.UUID]time.Duration{},
	}
}

func (f *fakeGTD) CaptureText(_ context.Context, _ uuid.UUID, content string) (uuid.UUID, error) {
	f.seq++
	id := uuid.New()
	f.items[id] = &fakeItem{Item: gtd.Item{ID: id, List: gtd.ListInbox, Content: content}, created: f.seq}
	return id, nil
}

func (f *fakeGTD) CaptureVoice(_ context.Context, userID uuid.UUID, fileID string, messageID int) (uuid.UUID, error) {
	f.voices = append(f.voices, capturedVoice{userID: userID, fileID: fileID, messageID: messageID})
	return uuid.New(), nil
}

// CaptureMessage joins an album's messages into one item, like the real one.
func (f *fakeGTD) CaptureMessage(_ context.Context, _ uuid.UUID, m gtd.Message) (uuid.UUID, bool, error) {
	if m.Content == "" && m.Media == nil {
		return uuid.Nil, false, gtd.ErrEmptyContent
	}
	var album *fakeItem
	for _, it := range f.items {
		if m.MediaGroupID != "" && it.mediaGroupID == m.MediaGroupID {
			album = it
		}
	}
	created := album == nil
	if created {
		f.seq++
		id := uuid.New()
		album = &fakeItem{Item: gtd.Item{ID: id, List: gtd.ListInbox, Forward: m.Forward}, created: f.seq, mediaGroupID: m.MediaGroupID}
		f.items[id] = album
	}
	if album.Content == "" {
		album.Content = m.Content
	}
	if m.Media != nil {
		album.media = append(album.media, *m.Media)
	}
	return album.ID, created, nil
}

func (f *fakeGTD) SetCaptionPrompt(_ context.Context, _ uuid.UUID, itemID uuid.UUID, promptID int) error {
	f.items[itemID].captionPrompt = promptID
	return nil
}

func (f *fakeGTD) Caption(_ context.Context, _ uuid.UUID, promptID int, text string) (bool, error) {
	for _, it := range f.items {
		if it.captionPrompt == promptID {
			it.Content, it.captionPrompt = text, 0
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeGTD) Media(_ context.Context, _ uuid.UUID, itemID uuid.UUID) ([]gtd.Media, error) {
	return f.items[itemID].media, nil
}

func (f *fakeGTD) OldestInbox(context.Context, uuid.UUID) (gtd.Item, error) {
	var oldest *fakeItem
	for _, it := range f.items {
		if it.List == gtd.ListInbox && !it.Done && it.Content != "" && (oldest == nil || it.created < oldest.created) {
			oldest = it
		}
	}
	if oldest == nil {
		return gtd.Item{}, gtd.ErrInboxEmpty
	}
	return oldest.Item, nil
}

func (f *fakeGTD) Item(_ context.Context, _ uuid.UUID, id uuid.UUID) (gtd.Item, error) {
	it, ok := f.items[id]
	if !ok {
		return gtd.Item{}, gtd.ErrNotFound
	}
	return it.Item, nil
}

func (f *fakeGTD) Retitle(_ context.Context, _ uuid.UUID, id uuid.UUID, title string) error {
	it, ok := f.items[id]
	if !ok {
		return gtd.ErrNotFound
	}
	rest, _ := strings.CutPrefix(it.Content, title)
	it.Content, it.Description = title, strings.TrimSpace(rest)
	return nil
}

func (f *fakeGTD) SetRecurrence(_ context.Context, _ uuid.UUID, id uuid.UUID, rule string) error {
	it, ok := f.items[id]
	if !ok || it.List != gtd.ListCalendar || it.Done {
		return gtd.ErrNotOpen
	}
	it.entry.Recurrence = rule
	return nil
}

func (f *fakeGTD) Restore(_ context.Context, _ uuid.UUID, id uuid.UUID) error {
	it, ok := f.items[id]
	if !ok || it.List != gtd.ListTrash {
		return gtd.ErrNotInTrash
	}
	it.List = gtd.ListInbox
	return nil
}

func (f *fakeGTD) DeleteForever(_ context.Context, _ uuid.UUID, id uuid.UUID) error {
	it, ok := f.items[id]
	if !ok || it.List != gtd.ListTrash {
		return gtd.ErrNotInTrash
	}
	if f.pushPending {
		return gtd.ErrPushPending
	}
	delete(f.items, id)
	return nil
}

func (f *fakeGTD) Contexts(context.Context, uuid.UUID) ([]gtd.Context, error) { return f.contexts, nil }

func (f *fakeGTD) Clarify(_ context.Context, _ uuid.UUID, id uuid.UUID, d gtd.Decision) error {
	it, ok := f.items[id]
	if !ok || it.List != gtd.ListInbox || it.Done {
		return gtd.ErrNotInInbox
	}
	contextID := uuid.Nil
	switch d := d.(type) {
	case gtd.Next:
		contextID = d.ContextID
	case gtd.Project:
		contextID = d.FirstContextID
	}
	if contextID != uuid.Nil && !slices.ContainsFunc(f.contexts, func(c gtd.Context) bool { return c.ID == contextID }) {
		return gtd.ErrContextNotFound
	}
	f.decisions[id] = d
	if _, done := d.(gtd.DoneNow); done {
		it.Done = true
	} else {
		it.List = "clarified"
	}
	return nil
}

type fakeDialogs struct{ m map[uuid.UUID]Dialog }

func (f *fakeDialogs) Load(_ context.Context, u uuid.UUID) (Dialog, error) { return f.m[u], nil }
func (f *fakeDialogs) Save(_ context.Context, u uuid.UUID, d Dialog) error {
	f.m[u] = d
	return nil
}

func (f *fakeDialogs) Clear(_ context.Context, u uuid.UUID) error {
	delete(f.m, u)
	return nil
}

// ---- harness ----

const tgUser int64 = 42

const boardURL = "https://belka.example/app/"

type harness struct {
	t       *testing.T
	h       *Handlers
	ids     *fakeIdentity
	set     *fakeSettings
	gtd     *fakeGTD
	dialogs *fakeDialogs
	// Telegram message IDs, as the bot would assign them to sent messages.
	lastMessageID int
	lastPromptID  int
}

func newHarness(t *testing.T) *harness {
	ids := &fakeIdentity{users: map[int64]identity.User{}}
	g := newFakeGTD()
	d := &fakeDialogs{m: map[uuid.UUID]Dialog{}}
	st := &fakeSettings{ids: ids, schedule: map[uuid.UUID]rituals.Schedule{}}
	h := NewHandlers(ids, g, st, d, true, nil, "") // TestBoardButton turns the board on
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	h.now = func() time.Time { return time.Date(2026, 12, 6, 15, 0, 0, 0, tbilisi) }
	h.albumWait = 0
	return &harness{t: t, h: h, ids: ids, set: st, gtd: g, dialogs: d}
}

// registered registers the Telegram user with the English locale and returns the user.
func (x *harness) registered() identity.User {
	x.t.Helper()
	u, err := x.ids.RegisterTelegram(x.t.Context(), tgUser, i18n.EN)
	if err != nil {
		x.t.Fatal(err)
	}
	return u
}

// capture puts content into the user's Inbox and returns the item ID.
func (x *harness) capture(u identity.User, content string) uuid.UUID {
	x.t.Helper()
	id, err := x.gtd.CaptureText(x.t.Context(), u.ID, content)
	if err != nil {
		x.t.Fatal(err)
	}
	return id
}

// must checks the response and delivers it like Bot.respond: sent prompts are reported with Prompted.
func (x *harness) must(r Response, err error) Response {
	x.t.Helper()
	if err != nil {
		x.t.Fatal(err)
	}
	assertCallbackData(x.t, r)
	if r.Replace != nil && r.Replace.Prompt {
		x.t.Fatalf("Replace %q is a prompt; Telegram cannot add ForceReply to an edited message", r.Replace.Text)
	}
	for _, s := range r.Send {
		x.lastMessageID++
		if s.Prompt {
			x.lastPromptID = x.lastMessageID
			if err := x.h.Prompted(x.t.Context(), tgUser, x.lastMessageID); err != nil {
				x.t.Fatal(err)
			}
		}
		if s.CaptionFor != uuid.Nil {
			x.lastPromptID = x.lastMessageID
			if err := x.h.CaptionPrompted(x.t.Context(), tgUser, s.CaptionFor, x.lastMessageID); err != nil {
				x.t.Fatal(err)
			}
		}
	}
	return r
}

// text sends a plain message; answer replies to the latest prompt; replyTo replies to message id.
func (x *harness) text(s string) Response { return x.replyTo(0, s) }

func (x *harness) answer(s string) Response {
	x.t.Helper()
	if x.lastPromptID == 0 {
		x.t.Fatal("no prompt to answer")
	}
	return x.replyTo(x.lastPromptID, s)
}

func (x *harness) replyTo(id int, s string) Response {
	return x.must(x.h.Text(x.t.Context(), tgUser, s, id))
}
func (x *harness) inbox() Response { return x.must(x.h.Inbox(x.t.Context(), tgUser)) }

// press presses the button with the given label in reply r.
func (x *harness) press(r Reply, label string) Response {
	x.t.Helper()
	for _, row := range r.Keyboard {
		for _, b := range row {
			if b.Text == label {
				return x.must(x.h.Callback(x.t.Context(), tgUser, b.Data))
			}
		}
	}
	x.t.Fatalf("no button %q in %q (keyboard %v)", label, r.Text, r.Keyboard)
	return Response{}
}

// last returns the newest message of a response: the last sent one, or Replace if nothing is sent.
func last(r Response) Reply {
	if len(r.Send) > 0 {
		return r.Send[len(r.Send)-1]
	}
	return *r.Replace
}

// assertCallbackData checks Telegram's 64-byte limit on every button.
func assertCallbackData(t *testing.T, r Response) {
	t.Helper()
	replies := r.Send
	if r.Replace != nil {
		replies = append([]Reply{*r.Replace}, replies...)
	}
	for _, reply := range replies {
		for _, row := range reply.Keyboard {
			for _, b := range row {
				if len(b.Data) > 64 {
					t.Errorf("callback data %q is %d bytes, Telegram allows 64", b.Data, len(b.Data))
				}
			}
		}
	}
}

func wantText(t *testing.T, got Reply, want string) {
	t.Helper()
	if !strings.Contains(got.Text, want) {
		t.Fatalf("reply %q does not contain %q", got.Text, want)
	}
}

// ---- registration and capture ----

func TestStartAsksNewUserForLanguage(t *testing.T) {
	x := newHarness(t)
	r := x.must(x.h.Start(t.Context(), tgUser))
	wantText(t, last(r), i18n.ChooseLanguage)
	if len(last(r).Keyboard[0]) != len(i18n.Locales) {
		t.Fatalf("keyboard = %v, want one button per locale", last(r).Keyboard)
	}
}

func TestChooseLanguageRegistersAndRemovesButtons(t *testing.T) {
	x := newHarness(t)
	start := x.must(x.h.Start(t.Context(), tgUser))

	r := x.press(last(start), "Русский")

	if got := x.ids.users[tgUser].Locale; got != i18n.RU {
		t.Fatalf("registered locale = %q, want ru", got)
	}
	if r.Replace == nil || len(r.Replace.Keyboard) != 0 {
		t.Fatalf("want the language message replaced without buttons, got %+v", r)
	}
	wantText(t, *r.Replace, i18n.T(i18n.RU, i18n.Welcome))

	// A second tap (e.g. from another device) greets in the original language.
	again := x.press(last(start), "English")
	wantText(t, *again.Replace, i18n.T(i18n.RU, i18n.Welcome))
}

func TestTextIsCapturedOnlyForRegisteredUsers(t *testing.T) {
	x := newHarness(t)
	wantText(t, last(x.text("buy milk")), i18n.StartFirst)
	if len(x.gtd.items) != 0 {
		t.Fatal("captured a message from an unregistered user")
	}

	x.registered()
	wantText(t, last(x.text("buy milk")), i18n.T(i18n.EN, i18n.Captured))
	if len(x.gtd.items) != 1 {
		t.Fatalf("items = %d, want 1", len(x.gtd.items))
	}
}

func TestUnknownCommandIsNotCaptured(t *testing.T) {
	x := newHarness(t)
	x.registered()
	wantText(t, last(x.text("/whatever")), i18n.T(i18n.EN, i18n.UnknownCommand))
	if len(x.gtd.items) != 0 {
		t.Fatal("captured an unknown command")
	}
}

// ---- clarify flow ----

func TestInboxEmpty(t *testing.T) {
	x := newHarness(t)
	x.registered()
	wantText(t, last(x.inbox()), i18n.T(i18n.EN, i18n.InboxEmpty))
}

// Each case walks the flow from "Is it actionable?" by pressing buttons
// and checks the resulting decision.
func TestClarifyByButtons(t *testing.T) {
	en := func(k i18n.Key) string { return i18n.T(i18n.EN, k) }
	yes, no := en(i18n.Yes), en(i18n.No)
	tests := []struct {
		name    string
		presses []string
		want    func(g *fakeGTD) gtd.Decision
	}{
		{"trash", []string{no, no}, func(*fakeGTD) gtd.Decision { return gtd.Trash{} }},
		{"note", []string{no, yes}, func(*fakeGTD) gtd.Decision { return gtd.Note{} }},
		{"someday", []string{yes, yes, no, no}, func(*fakeGTD) gtd.Decision { return gtd.Someday{} }},
		{"done now", []string{yes, yes, yes, yes, yes, en(i18n.DoneButton)}, func(*fakeGTD) gtd.Decision { return gtd.DoneNow{} }},
		{
			"next, over 2 minutes",
			[]string{yes, yes, yes, yes, no, "Calls"},
			func(g *fakeGTD) gtd.Decision { return gtd.Next{ContextID: g.contexts[1].ID} },
		},
		{
			"next, 2 minutes but later",
			[]string{yes, yes, yes, yes, yes, en(i18n.LaterButton), "Home"},
			func(g *fakeGTD) gtd.Decision { return gtd.Next{ContextID: g.contexts[0].ID} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newHarness(t)
			u := x.registered()
			id := x.capture(u, "buy milk")

			r := x.inbox()
			for _, label := range tt.presses {
				r = x.press(last(r), label)
			}

			if got, want := x.gtd.decisions[id], tt.want(x.gtd); !reflect.DeepEqual(got, want) {
				t.Fatalf("decision = %#v, want %#v", got, want)
			}
			if r.Replace == nil {
				t.Fatal("want the question message replaced with the result")
			}
			wantText(t, *r.Replace, "buy milk")
			wantText(t, last(Response{Send: r.Send}), en(i18n.InboxEmpty))
		})
	}
}

func TestClarifyMovesOnToTheNextItem(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	x.capture(u, "first")
	x.capture(u, "second")

	r := x.inbox()
	wantText(t, last(r), "first")
	r = x.press(last(r), i18n.T(i18n.EN, i18n.No))  // not actionable
	r = x.press(last(r), i18n.T(i18n.EN, i18n.Yes)) // useful → notes

	wantText(t, *r.Replace, "first")
	if len(r.Send) != 1 {
		t.Fatalf("want the next item sent, got %+v", r.Send)
	}
	wantText(t, r.Send[0], "second")
	wantText(t, r.Send[0], i18n.T(i18n.EN, i18n.QActionable))
}

func TestClarifyWaitingByText(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	id := x.capture(u, "report from Nino")

	r := x.inbox()
	r = x.press(last(r), i18n.T(i18n.EN, i18n.Yes)) // actionable
	r = x.press(last(r), i18n.T(i18n.EN, i18n.No))  // not mine
	wantText(t, *r.Replace, "report from Nino")
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskWaitingFor))

	choice := last(x.answer("  Nino "))
	wantText(t, choice, "report from Nino")
	wantText(t, choice, i18n.T(i18n.EN, i18n.AskExpected))
	if _, decided := x.gtd.decisions[id]; decided {
		t.Fatal("decided before the expected date was chosen")
	}

	r = x.press(choice, i18n.T(i18n.EN, i18n.NoDateButton))
	if got, want := x.gtd.decisions[id], (gtd.Waiting{For: "Nino"}); got != want {
		t.Fatalf("decision = %#v, want %#v", got, want)
	}
	wantText(t, *r.Replace, i18n.T(i18n.EN, i18n.DestWaiting))
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("dialog was not cleared")
	}
	// The next text is a capture again, not an answer.
	wantText(t, last(x.text("new thought")), i18n.T(i18n.EN, i18n.Captured))
}

func TestRetitleBeforeClarifying(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	id := x.capture(u, "call the bank about the card and the loan")

	r := x.press(last(x.inbox()), i18n.T(i18n.EN, i18n.RetitleButton))
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskTitle))

	question := last(x.answer(" call the bank "))
	if it := x.gtd.items[id]; it.Content != "call the bank" || it.Description != "about the card and the loan" {
		t.Fatalf("item = %q / %q", it.Content, it.Description)
	}
	wantText(t, question, "call the bank\n\nabout the card and the loan")
	wantText(t, question, i18n.T(i18n.EN, i18n.QActionable))
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("dialog was not cleared")
	}
	x.press(question, i18n.T(i18n.EN, i18n.Yes)) // the flow goes on with the new title
}

func TestClarifyCalendarByText(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	id := x.capture(u, "dentist")

	r := x.inbox()
	for _, label := range []string{"Yes", "Yes", "No", "Yes"} { // actionable, mine, not now, fixed date
		r = x.press(last(r), label)
	}
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskDate))

	// Each error is a new prompt; the next answer replies to it.
	wantText(t, last(x.answer("tomorrow")), i18n.T(i18n.EN, i18n.BadDate))
	wantText(t, last(x.answer("01.01.2020")), i18n.T(i18n.EN, i18n.PastDate))
	if _, decided := x.gtd.decisions[id]; decided {
		t.Fatal("decided on an invalid date")
	}

	x.answer("25.12 14:30")
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	want := gtd.Calendar{DueAt: time.Date(2026, 12, 25, 14, 30, 0, 0, tbilisi), AllDay: false}
	got, ok := x.gtd.decisions[id].(gtd.Calendar)
	if !ok || !got.DueAt.Equal(want.DueAt) || got.AllDay != want.AllDay {
		t.Fatalf("decision = %#v, want %#v", x.gtd.decisions[id], want)
	}
}

func TestClarifyRecurringByText(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	id := x.capture(u, "team sync")

	r := x.inbox()
	for _, label := range []string{"Yes", "Yes", "No", "Yes"} { // actionable, mine, not now, fixed date
		r = x.press(last(r), label)
	}
	moved := x.answer("25.12 14:30, Weekly")
	if got, ok := x.gtd.decisions[id].(gtd.Calendar); !ok || got.Recurrence != "weekly" {
		t.Fatalf("decision = %#v, want a weekly calendar item", x.gtd.decisions[id])
	}
	wantText(t, moved.Send[0], "↻ "+i18n.T(i18n.EN, i18n.RepeatWeekly))
}

func TestSplitRecurrence(t *testing.T) {
	cases := []struct{ text, date, rule string }{
		{"25.12 14:30", "25.12 14:30", ""},
		{"25.12, каждый день", "25.12", "daily"},
		{"25.12 9:00,  Каждую неделю ", "25.12 9:00", "weekly"},
		{"31.01, ежемесячно", "31.01", "monthly"},
		{"25.12, monthly", "25.12", "monthly"},
		{"25.12, yearly", "25.12, yearly", ""}, // not a rule: the whole text is a bad date
	}
	for _, c := range cases {
		if date, rule := splitRecurrence(c.text); date != c.date || rule != c.rule {
			t.Errorf("splitRecurrence(%q) = %q, %q; want %q, %q", c.text, date, rule, c.date, c.rule)
		}
	}
}

func TestStopRepeatingInTheCalendar(t *testing.T) {
	x := newHarness(t)
	x.registered()
	rent := x.gtd.put(gtd.ListCalendar, "pay the rent", gtd.Entry{DueAt: tbilisiDay(t, 25), DueAllDay: true, Recurrence: "monthly"})
	x.gtd.put(gtd.ListCalendar, "dentist", gtd.Entry{DueAt: tbilisiDay(t, 26), DueAllDay: true})

	r := last(x.browse(viewCalendar))
	wantText(t, r, "pay the rent · ↻ "+i18n.T(i18n.EN, i18n.RepeatMonthly))
	if hasButton(r, "✕↻ 2") {
		t.Fatal("a one-off item has a stop repeating button")
	}
	r = *x.press(r, "✕↻ 1").Replace
	wantText(t, r, "✕↻ “pay the rent” no longer repeats.")
	if x.gtd.items[rent].entry.Recurrence != "" || hasButton(r, "✕↻ 1") {
		t.Fatal("the item still repeats")
	}
}

func TestClarifyProject(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	id := x.capture(u, "renovate the kitchen")

	r := x.inbox()
	for _, label := range []string{"Yes", "Yes", "Yes", "No"} { // actionable, mine, now, not single step
		r = x.press(last(r), label)
	}
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskOutcome))
	wantText(t, last(x.answer("new kitchen installed")), i18n.T(i18n.EN, i18n.AskPlan))
	wantText(t, last(x.answer(i18n.SkipAnswer)), i18n.T(i18n.EN, i18n.AskFirstStep))
	r = x.answer("call the designer")
	wantText(t, last(r), i18n.T(i18n.EN, i18n.AskContext))

	// Replying again instead of choosing shows the contexts again.
	wantText(t, last(x.answer("hmm")), i18n.T(i18n.EN, i18n.AskContext))

	x.press(last(r), "Calls")
	want := gtd.Project{Outcome: "new kitchen installed", Plan: "", FirstStep: "call the designer", FirstContextID: x.gtd.contexts[1].ID}
	if got := x.gtd.decisions[id]; got != want {
		t.Fatalf("decision = %#v, want %#v", got, want)
	}
}

// A context deleted before its button is pressed: the contexts are asked again,
// and the answers so far are kept.
func TestClarifyContextDeletedMeanwhile(t *testing.T) {
	tests := []struct {
		name string
		ask  func(x *harness) Reply // walks to the context question
		want func(g *fakeGTD) gtd.Decision
	}{
		{
			"next action",
			func(x *harness) Reply {
				r := x.inbox()
				for _, label := range []string{"Yes", "Yes", "Yes", "Yes", "No"} { // actionable, mine, now, single step, over 2 minutes
					r = x.press(last(r), label)
				}
				return last(r)
			},
			func(g *fakeGTD) gtd.Decision { return gtd.Next{ContextID: g.contexts[1].ID} },
		},
		{
			"project",
			func(x *harness) Reply {
				r := x.inbox()
				for _, label := range []string{"Yes", "Yes", "Yes", "No"} { // actionable, mine, now, not single step
					r = x.press(last(r), label)
				}
				x.answer("new kitchen installed")
				x.answer(i18n.SkipAnswer)
				return last(x.answer("call the designer"))
			},
			func(g *fakeGTD) gtd.Decision {
				return gtd.Project{Outcome: "new kitchen installed", FirstStep: "call the designer", FirstContextID: g.contexts[1].ID}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newHarness(t)
			u := x.registered()
			id := x.capture(u, "renovate the kitchen")
			choice := tt.ask(x)
			wantText(t, choice, i18n.T(i18n.EN, i18n.AskContext))
			if err := x.gtd.DeleteContext(t.Context(), u.ID, x.gtd.contexts[1].ID); err != nil { // Calls
				t.Fatal(err)
			}

			again := x.press(choice, "Calls")
			if again.Replace == nil {
				t.Fatalf("after the context was deleted: %+v, want the contexts again", again)
			}
			var labels []string
			for _, row := range again.Replace.Keyboard {
				for _, b := range row {
					labels = append(labels, b.Text)
				}
			}
			if !slices.Equal(labels, []string{"Home", "Work"}) {
				t.Fatalf("contexts asked again: %v, want [Home Work]", labels)
			}
			wantText(t, *again.Replace, i18n.T(i18n.EN, i18n.AskContext))
			if _, decided := x.gtd.decisions[id]; decided {
				t.Fatal("decided with a deleted context")
			}

			x.press(*again.Replace, "Work")
			want := tt.want(x.gtd) // contexts[1] is Work now
			if got := x.gtd.decisions[id]; !reflect.DeepEqual(got, want) {
				t.Fatalf("decision = %#v, want %#v", got, want)
			}
		})
	}
}

func TestStaleButtonIsReportedAsAlreadySorted(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	x.capture(u, "x")

	question := last(x.inbox())
	useful := last(x.press(question, "No")) // not actionable → "useful later?"
	x.press(useful, "No")                   // → trash

	r := x.press(question, "No") // the first button again, after the item was sorted
	wantText(t, *r.Replace, i18n.T(i18n.EN, i18n.AlreadySorted))
}

// Only a reply to the latest prompt answers it; any other text is a capture,
// so a thought typed mid-dialog is never lost.
func TestTextDuringDialogIsCapturedUnlessReplyToPrompt(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	id := x.capture(u, "report from Nino")
	r := x.press(last(x.inbox()), "Yes") // actionable → "yours?"
	x.press(last(r), "No")               // not mine → "who?"
	prompt := x.lastPromptID

	wantText(t, last(x.text("buy bread")), i18n.T(i18n.EN, i18n.CapturedNotAnswer))
	wantText(t, last(x.replyTo(prompt-1, "call mom")), i18n.T(i18n.EN, i18n.CapturedNotAnswer)) // reply to another message
	if _, decided := x.gtd.decisions[id]; decided {
		t.Fatal("a non-reply answered the question")
	}
	if len(x.gtd.items) != 3 {
		t.Fatalf("items = %d, want both texts captured", len(x.gtd.items))
	}
	if x.dialogs.m[u.ID].Step != stepWaitingFor {
		t.Fatal("capture ended the dialog")
	}

	x.press(last(x.replyTo(prompt, "Nino")), i18n.T(i18n.EN, i18n.NoDateButton))
	if got, want := x.gtd.decisions[id], (gtd.Waiting{For: "Nino"}); got != want {
		t.Fatalf("decision = %#v, want %#v", got, want)
	}
}

func TestPromptedAfterDialogEndedIsIgnored(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	if err := x.h.Prompted(t.Context(), tgUser, 7); err != nil {
		t.Fatal(err)
	}
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("Prompted started a dialog")
	}
}

func TestCommandDuringDialogKeepsDialog(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	x.capture(u, "x")
	r := x.press(last(x.inbox()), "Yes") // actionable → "yours?"
	x.press(last(r), "No")               // not mine → "who?"

	wantText(t, last(x.text("/unknown")), i18n.T(i18n.EN, i18n.UnknownCommand))
	if x.dialogs.m[u.ID].Step != stepWaitingFor {
		t.Fatalf("dialog step = %q, want %q", x.dialogs.m[u.ID].Step, stepWaitingFor)
	}

	wantText(t, last(x.must(x.h.Cancel(t.Context(), tgUser))), i18n.T(i18n.EN, i18n.ClarifyStopped))
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("/cancel did not clear the dialog")
	}
}

func TestLongContentIsShortenedInMessages(t *testing.T) {
	long := strings.Repeat("я", maxShownContent+50)
	got := shown(long)
	if n := len([]rune(got)); n != maxShownContent+1 {
		t.Fatalf("shown length = %d runes, want %d", n, maxShownContent+1)
	}
	if shown("short") != "short" {
		t.Fatal("short content must be shown as is")
	}
}

func TestIDEncodingRoundTrip(t *testing.T) {
	for range 100 {
		id := uuid.New()
		enc := encodeID(id)
		if len(enc) != 22 {
			t.Fatalf("encoded length = %d, want 22", len(enc))
		}
		dec, err := decodeID(enc)
		if err != nil || dec != id {
			t.Fatalf("decode(encode(%s)) = %s, %v", id, dec, err)
		}
	}
	if _, err := decodeID("not base64!"); err == nil {
		t.Fatal("want an error for invalid input")
	}
}

func TestHelp(t *testing.T) {
	x := newHarness(t)
	wantText(t, last(x.must(x.h.Help(t.Context(), tgUser))), i18n.StartFirst)

	x.registered()
	r := last(x.must(x.h.Help(t.Context(), tgUser)))
	wantText(t, r, i18n.T(i18n.EN, i18n.Help))
	for _, cmd := range menu(i18n.EN) {
		if cmd.Command != "help" && !strings.Contains(r.Text, "/"+cmd.Command) {
			t.Errorf("help does not mention /%s", cmd.Command)
		}
	}
}

// boardButton is the button that opens the web board, or nil.
func boardButton(r Reply) *Button {
	for _, row := range r.Keyboard {
		for _, b := range row {
			if b.WebApp != "" {
				return &b
			}
		}
	}
	return nil
}

func TestBoardButton(t *testing.T) {
	x := newHarness(t)
	x.h.boardURL = boardURL
	wantText(t, last(x.must(x.h.Board(t.Context(), tgUser))), i18n.StartFirst)

	u := x.registered()
	x.gtd.put(gtd.ListNext, "call mom", gtd.Entry{ContextName: "Calls"})
	for name, r := range map[string]Reply{
		"board":    last(x.must(x.h.Board(t.Context(), tgUser))),
		"start":    last(x.must(x.h.Start(t.Context(), tgUser))),
		"help":     last(x.must(x.h.Help(t.Context(), tgUser))),
		"next":     last(x.must(x.h.Browse(t.Context(), tgUser, viewNext))),
		"empty":    last(x.must(x.h.Browse(t.Context(), tgUser, viewSomeday))),
		"projects": last(x.must(x.h.Browse(t.Context(), tgUser, viewProjects))),
	} {
		if b := boardButton(r); b == nil || b.WebApp != boardURL || b.Text != i18n.T(u.Locale, i18n.OpenBoard) {
			t.Errorf("%s: board button = %+v", name, b)
		}
	}

	x.h.boardURL = ""
	r := last(x.must(x.h.Board(t.Context(), tgUser)))
	wantText(t, r, i18n.T(u.Locale, i18n.BoardOff))
	if b := boardButton(last(x.must(x.h.Browse(t.Context(), tgUser, viewNext)))); b != nil {
		t.Errorf("board off: list has %+v", b)
	}
}
