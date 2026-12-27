package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/google"
	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

type fakeUsers map[int64]identity.User

func (f fakeUsers) FindByTelegramID(_ context.Context, telegramID int64) (identity.User, error) {
	u, ok := f[telegramID]
	if !ok {
		return identity.User{}, identity.ErrNotFound
	}
	return u, nil
}

type fakeSessions map[string]Session

func (f fakeSessions) Create(_ context.Context, userID uuid.UUID, telegramID int64) (string, error) {
	token := "token-" + userID.String()
	f[token] = Session{User: identity.User{ID: userID, Locale: i18n.EN, Timezone: "Asia/Tbilisi"}, TelegramID: telegramID}
	return token, nil
}

func (f fakeSessions) Session(_ context.Context, token string) (Session, error) {
	s, ok := f[token]
	if !ok {
		return Session{}, ErrNoSession
	}
	return s, nil
}

func (f fakeSessions) Delete(_ context.Context, token string) error {
	delete(f, token)
	return nil
}

// fakeGTD holds one user's items; other users see none of them.
type fakeGTD struct {
	owner      uuid.UUID
	lists      map[gtd.List][]gtd.Entry
	items      map[uuid.UUID]gtd.Item
	media      map[uuid.UUID][]gtd.Media
	moves      map[uuid.UUID]gtd.Decision
	comments   map[uuid.UUID][]gtd.Comment // by item
	filter     gtd.Filter                  // the last one the board asked for
	tags       map[uuid.UUID][]string
	props      map[uuid.UUID][]gtd.Property
	captured   []string
	recurrence map[uuid.UUID]string
}

func (f *fakeGTD) mine(userID, itemID uuid.UUID) error {
	if _, ok := f.items[itemID]; !ok || userID != f.owner {
		return gtd.ErrNotFound
	}
	return nil
}

func (f *fakeGTD) FilteredPage(_ context.Context, _ uuid.UUID, list gtd.List, filter gtd.Filter, _ int) ([]gtd.Entry, bool, error) {
	f.filter = filter
	return f.lists[list], false, nil
}

func (f *fakeGTD) ActiveProjects(context.Context, uuid.UUID, int, int) ([]gtd.ProjectSummary, bool, error) {
	return []gtd.ProjectSummary{{ID: uuid.New(), Title: "kitchen", NextActions: 0}}, false, nil
}

func (f *fakeGTD) Contexts(context.Context, uuid.UUID) ([]gtd.Context, error) {
	return []gtd.Context{{ID: uuid.New(), Name: "Home"}}, nil
}

func (f *fakeGTD) Item(_ context.Context, userID, itemID uuid.UUID) (gtd.Item, error) {
	if err := f.mine(userID, itemID); err != nil {
		return gtd.Item{}, err
	}
	return f.items[itemID], nil
}

func (f *fakeGTD) Media(_ context.Context, userID, itemID uuid.UUID) ([]gtd.Media, error) {
	if userID != f.owner {
		return nil, nil
	}
	return f.media[itemID], nil
}

func (f *fakeGTD) CaptureText(_ context.Context, _ uuid.UUID, content string) (uuid.UUID, error) {
	if strings.TrimSpace(content) == "" {
		return uuid.Nil, gtd.ErrEmptyContent
	}
	f.captured = append(f.captured, content)
	return uuid.New(), nil
}

func (f *fakeGTD) Comments(_ context.Context, userID, itemID uuid.UUID) ([]gtd.Comment, error) {
	if err := f.mine(userID, itemID); err != nil {
		return nil, err
	}
	return f.comments[itemID], nil
}

func (f *fakeGTD) AddComment(_ context.Context, userID, itemID uuid.UUID, body string) (gtd.Comment, error) {
	if err := f.mine(userID, itemID); err != nil {
		return gtd.Comment{}, err
	}
	if strings.TrimSpace(body) == "" {
		return gtd.Comment{}, gtd.ErrEmptyContent
	}
	c := gtd.Comment{ID: uuid.New(), Body: body, CreatedAt: authNow}
	f.comments[itemID] = append(f.comments[itemID], c)
	return c, nil
}

func (f *fakeGTD) EditComment(_ context.Context, userID, commentID uuid.UUID, body string) (gtd.Comment, error) {
	for itemID, comments := range f.comments {
		for n, c := range comments {
			if c.ID == commentID && userID == f.owner {
				edited := authNow
				comments[n].Body, comments[n].EditedAt = body, &edited
				f.comments[itemID] = comments
				return comments[n], nil
			}
		}
	}
	return gtd.Comment{}, gtd.ErrCommentNotFound
}

func (f *fakeGTD) DeleteComment(_ context.Context, userID, commentID uuid.UUID) error {
	for itemID, comments := range f.comments {
		for n, c := range comments {
			if c.ID == commentID && userID == f.owner {
				f.comments[itemID] = append(comments[:n], comments[n+1:]...)
				return nil
			}
		}
	}
	return gtd.ErrCommentNotFound
}

func (f *fakeGTD) ItemTags(_ context.Context, userID, itemID uuid.UUID) ([]string, error) {
	if err := f.mine(userID, itemID); err != nil {
		return nil, err
	}
	return f.tags[itemID], nil
}

func (f *fakeGTD) ListPage(_ context.Context, _ uuid.UUID, list gtd.List, _, _ int) ([]gtd.Entry, bool, error) {
	return f.lists[list], false, nil
}

func (f *fakeGTD) Restore(_ context.Context, userID, itemID uuid.UUID) error {
	if f.mine(userID, itemID) != nil || f.items[itemID].List != gtd.ListTrash {
		return gtd.ErrNotInTrash
	}
	it := f.items[itemID]
	it.List = gtd.ListInbox
	f.items[itemID] = it
	return nil
}

func (f *fakeGTD) DeleteForever(_ context.Context, userID, itemID uuid.UUID) error {
	if f.mine(userID, itemID) != nil || f.items[itemID].List != gtd.ListTrash {
		return gtd.ErrNotInTrash
	}
	delete(f.items, itemID)
	return nil
}

func (f *fakeGTD) SetRecurrence(_ context.Context, userID, itemID uuid.UUID, rule string) error {
	if !gtd.ValidRecurrence(rule) {
		return gtd.ErrBadRecurrence
	}
	if f.mine(userID, itemID) != nil || f.items[itemID].List != gtd.ListCalendar {
		return gtd.ErrNotOpen
	}
	f.recurrence[itemID] = rule
	return nil
}

func (f *fakeGTD) SetText(_ context.Context, userID, itemID uuid.UUID, title, description string) error {
	if err := f.mine(userID, itemID); err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		return gtd.ErrEmptyContent
	}
	it := f.items[itemID]
	it.Content, it.Description = title, description
	f.items[itemID] = it
	return nil
}

func (f *fakeGTD) SetTags(_ context.Context, userID, itemID uuid.UUID, tags []string) ([]string, error) {
	if err := f.mine(userID, itemID); err != nil {
		return nil, err
	}
	for _, t := range tags {
		if strings.ContainsAny(t, " ,") {
			return nil, gtd.ErrBadTag
		}
	}
	f.tags[itemID] = tags
	return tags, nil
}

func (f *fakeGTD) ItemProperties(_ context.Context, userID, itemID uuid.UUID) ([]gtd.Property, error) {
	if err := f.mine(userID, itemID); err != nil {
		return nil, err
	}
	return f.props[itemID], nil
}

func (f *fakeGTD) SetProperties(_ context.Context, userID, itemID uuid.UUID, props []gtd.Property) ([]gtd.Property, error) {
	if err := f.mine(userID, itemID); err != nil {
		return nil, err
	}
	for _, p := range props {
		if p.Key == "" {
			return nil, gtd.ErrBadProperty
		}
	}
	f.props[itemID] = props
	return props, nil
}

func (f *fakeGTD) TagNames(context.Context, uuid.UUID) ([]string, error) {
	return []string{"trip"}, nil
}

func (f *fakeGTD) PropertyValues(context.Context, uuid.UUID) (map[string][]string, error) {
	return map[string][]string{"area": {"Work"}}, nil
}

func (f *fakeGTD) Complete(_ context.Context, userID, itemID uuid.UUID) error {
	if err := f.mine(userID, itemID); err != nil {
		return gtd.ErrNotOpen
	}
	return nil
}

func (f *fakeGTD) Move(_ context.Context, userID, itemID uuid.UUID, d gtd.Decision) error {
	if err := f.mine(userID, itemID); err != nil {
		return gtd.ErrNotOpen
	}
	f.moves[itemID] = d
	return nil
}

// fakeTelegram serves files from a test server; "big" files are over the Bot API limit.
type fakeTelegram struct {
	fileServer string
	sent       map[int64][]gtd.Media
}

func (f *fakeTelegram) FileLink(_ context.Context, fileID string) (string, bool, error) {
	if strings.HasPrefix(fileID, "big") {
		return "", true, nil
	}
	return f.fileServer + "/file/" + fileID, false, nil
}

func (f *fakeTelegram) SendMedia(_ context.Context, telegramID int64, media []gtd.Media) error {
	f.sent[telegramID] = media
	return nil
}

const tgOwner int64 = 42

type apiHarness struct {
	t        *testing.T
	srv      *Server
	mux      *http.ServeMux
	gtd      *fakeGTD
	telegram *fakeTelegram
	owner    uuid.UUID
	token    string
}

func newAPIHarness(t *testing.T) *apiHarness {
	t.Helper()
	owner := uuid.New()
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := "bytes of " + strings.TrimPrefix(r.URL.Path, "/file/")
		if rng := r.Header.Get("Range"); rng != "" {
			w.Header().Set("Content-Range", "bytes 0-3/"+strconv.Itoa(len(body)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, body[:4])
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(files.Close)
	g := &fakeGTD{
		owner: owner, lists: map[gtd.List][]gtd.Entry{}, items: map[uuid.UUID]gtd.Item{},
		media: map[uuid.UUID][]gtd.Media{}, moves: map[uuid.UUID]gtd.Decision{},
		comments: map[uuid.UUID][]gtd.Comment{}, tags: map[uuid.UUID][]string{}, props: map[uuid.UUID][]gtd.Property{},
		recurrence: map[uuid.UUID]string{},
	}
	tg := &fakeTelegram{fileServer: files.URL, sent: map[int64][]gtd.Media{}}
	users := fakeUsers{tgOwner: {ID: owner, Locale: i18n.EN, Timezone: "Asia/Tbilisi"}}
	srv, err := NewServer(users, fakeSessions{}, g, tg, nil, testToken, "belka_bot", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	srv.now = func() time.Time { return authNow }
	mux := http.NewServeMux()
	srv.Routes(mux)
	x := &apiHarness{t: t, srv: srv, mux: mux, gtd: g, telegram: tg, owner: owner}
	x.token = x.signIn(initData(authNow, `{"id":42}`)).token(t)
	return x
}

type result struct{ *httptest.ResponseRecorder }

func (r result) token(t *testing.T) string {
	t.Helper()
	var body struct{ Token string }
	r.decode(t, &body)
	if body.Token == "" {
		t.Fatalf("no token: %d %s", r.Code, r.Body)
	}
	return body.Token
}

func (r result) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", r.Body, err)
	}
}

// wantProblem checks the status and the error code.
func (r result) wantProblem(t *testing.T, status int, code string) {
	t.Helper()
	var p struct{ Code string }
	r.decode(t, &p)
	if r.Code != status || p.Code != code {
		t.Fatalf("got %d %q, want %d %q", r.Code, p.Code, status, code)
	}
}

func (x *apiHarness) do(method, path, token string, body any, header ...string) result {
	x.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			x.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequestWithContext(x.t.Context(), method, path, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	x.mux.ServeHTTP(rec, req)
	return result{rec}
}

func (x *apiHarness) signIn(data string) result {
	return x.do("POST", "/api/v1/auth/webapp", "", map[string]string{"init_data": data})
}

func TestSignIn(t *testing.T) {
	x := newAPIHarness(t)
	x.signIn(initData(authNow, `{"id":7}`)).wantProblem(t, http.StatusForbidden, "start_bot_first")
	x.signIn(initData(authNow.Add(-48*time.Hour), `{"id":42}`)).wantProblem(t, http.StatusUnauthorized, "bad_login")

	widget := widgetFields(authNow)
	body := map[string]any{
		"id": 42, "first_name": widget["first_name"], "username": widget["username"],
		"auth_date": authNow.Unix(), "hash": widget["hash"],
	}
	if token := x.do("POST", "/api/v1/auth/widget", "", body).token(t); token == "" {
		t.Fatal("widget sign-in gave no token")
	}

	var me map[string]any
	x.do("GET", "/api/v1/me", x.token, nil).decode(t, &me)
	if me["locale"] != "en" || me["timezone"] != "Asia/Tbilisi" {
		t.Fatalf("me = %v", me)
	}
	if r := x.do("POST", "/api/v1/auth/logout", x.token, nil); r.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", r.Code)
	}
	x.do("GET", "/api/v1/me", x.token, nil).wantProblem(t, http.StatusUnauthorized, "unauthorized")
	x.do("GET", "/api/v1/board", "", nil).wantProblem(t, http.StatusUnauthorized, "unauthorized")
}

func TestBoard(t *testing.T) {
	x := newAPIHarness(t)
	photoItem := uuid.New()
	x.gtd.lists[gtd.ListNext] = []gtd.Entry{{
		ID: photoItem, Content: "receipt", ContextName: "Home", Comments: 2, Tags: []string{"trip"},
		Cover: &gtd.Media{Kind: gtd.MediaVideo, FileID: "clip", ThumbFileID: "clip-thumb"},
	}}
	x.gtd.lists[gtd.ListCalendar] = []gtd.Entry{{
		ID: uuid.New(), Content: "team sync", ReadOnly: true, MeetingURL: "https://zoom.us/j/1",
		DueAt: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC),
	}}
	x.gtd.media[photoItem] = []gtd.Media{*x.gtd.lists[gtd.ListNext][0].Cover}

	r := x.do("GET", "/api/v1/board", x.token, nil)
	var board struct {
		Lists map[string]struct {
			Cards []cardJSON
			More  bool
		}
		Projects   []projectJSON
		Contexts   []contextJSON
		Tags       []string
		Properties map[string][]string
	}
	r.decode(t, &board)
	if len(board.Tags) != 1 || len(board.Properties["area"]) != 1 {
		t.Fatalf("board tags = %v, properties = %v", board.Tags, board.Properties)
	}
	if len(board.Lists) != 6 || len(board.Lists["inbox"].Cards) != 0 || len(board.Projects) != 1 || len(board.Contexts) != 1 {
		t.Fatalf("board = %s", r.Body)
	}
	next := board.Lists["next"].Cards[0]
	if next.ContextName != "Home" || next.Comments != 2 || len(next.Tags) != 1 || next.Cover == nil || next.Cover.Kind != "video" || next.Cover.ThumbURL == nil {
		t.Fatalf("next card = %+v", next)
	}
	cal := board.Lists["calendar"].Cards[0]
	if !cal.ReadOnly || cal.DueAt == nil || cal.Cover != nil || cal.MeetingURL != "https://zoom.us/j/1" {
		t.Fatalf("calendar card = %+v", cal)
	}

	thumb := x.do("GET", *next.Cover.ThumbURL, "", nil)
	if thumb.Code != http.StatusOK || thumb.Body.String() != "bytes of clip-thumb" || thumb.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbnail = %d %q %q", thumb.Code, thumb.Body, thumb.Header().Get("Content-Type"))
	}
}

func TestMediaLinks(t *testing.T) {
	x := newAPIHarness(t)
	id := uuid.New()
	x.gtd.items[id] = gtd.Item{
		ID: id, List: gtd.ListInbox, Content: "trip",
		Forward: gtd.Forward{From: "Go News", URL: "https://t.me/gonews/7"},
	}
	x.gtd.media[id] = []gtd.Media{{Kind: gtd.MediaPhoto, FileID: "pic"}, {Kind: gtd.MediaVideo, FileID: "big-clip", ThumbFileID: "big-thumb"}}

	x.gtd.comments[id] = []gtd.Comment{{ID: uuid.New(), Body: "tickets", CreatedAt: authNow}}

	var item struct {
		Comments    []commentJSON
		ForwardFrom string `json:"forward_from"`
		Media       []mediaJSON
	}
	x.do("GET", "/api/v1/items/"+id.String(), x.token, nil).decode(t, &item)
	if len(item.Comments) != 1 || item.Comments[0].Body != "tickets" || item.ForwardFrom != "Go News" || len(item.Media) != 2 {
		t.Fatalf("item = %+v", item)
	}

	photo := x.do("GET", item.Media[0].URL, "", nil)
	if photo.Code != http.StatusOK || photo.Body.String() != "bytes of pic" {
		t.Fatalf("photo = %d %q", photo.Code, photo.Body)
	}
	part := x.do("GET", item.Media[0].URL, "", nil, "Range", "bytes=0-3")
	if part.Code != http.StatusPartialContent || part.Header().Get("Content-Range") == "" {
		t.Fatalf("range = %d %v", part.Code, part.Header())
	}
	x.do("GET", item.Media[1].URL, "", nil).wantProblem(t, http.StatusRequestEntityTooLarge, "file_too_large")

	other := strings.Replace(item.Media[0].URL, x.owner.String(), uuid.New().String(), 1)
	x.do("GET", other, "", nil).wantProblem(t, http.StatusForbidden, "bad_media_link")
	x.do("GET", strings.Replace(item.Media[0].URL, "/0?", "/1?", 1), "", nil).wantProblem(t, http.StatusForbidden, "bad_media_link")
	x.srv.now = func() time.Time { return authNow.Add(2 * time.Hour) }
	x.do("GET", item.Media[0].URL, "", nil).wantProblem(t, http.StatusForbidden, "bad_media_link")

	if r := x.do("POST", "/api/v1/items/"+id.String()+"/send-media", x.token, nil); r.Code != http.StatusNoContent || len(x.telegram.sent[tgOwner]) != 2 {
		t.Fatalf("send-media = %d, sent %v", r.Code, x.telegram.sent)
	}
}

func TestItemEventDetails(t *testing.T) {
	x := newAPIHarness(t)
	id := uuid.New()
	x.gtd.items[id] = gtd.Item{
		ID: id, List: gtd.ListCalendar, Content: "standup",
		Event: gtd.EventDetails{MeetingURL: "https://zoom.us/j/1", Location: "Room 4", Description: "Agenda"},
	}
	var item struct {
		MeetingURL  string `json:"meeting_url"`
		Location    string
		Description string `json:"google_description"`
	}
	x.do("GET", "/api/v1/items/"+id.String(), x.token, nil).decode(t, &item)
	if item.MeetingURL != "https://zoom.us/j/1" || item.Location != "Room 4" || item.Description != "Agenda" {
		t.Fatalf("item = %+v", item)
	}
}

func TestItemChanges(t *testing.T) {
	x := newAPIHarness(t)
	id := uuid.New()
	x.gtd.items[id] = gtd.Item{ID: id, List: gtd.ListInbox, Content: "trip"}
	path := "/api/v1/items/" + id.String()

	if r := x.do("POST", "/api/v1/items", x.token, map[string]string{"content": "buy milk"}); r.Code != http.StatusCreated || x.gtd.captured[0] != "buy milk" {
		t.Fatalf("add = %d %v", r.Code, x.gtd.captured)
	}
	x.do("POST", "/api/v1/items", x.token, map[string]string{"content": " "}).wantProblem(t, http.StatusUnprocessableEntity, "empty_content")

	move := func(d map[string]any) result {
		return x.do("POST", path+"/move", x.token, map[string]any{"decision": d})
	}
	if r := move(map[string]any{"type": "waiting", "waiting_for": "Nino", "expected_on": "2026-12-20"}); r.Code != http.StatusNoContent {
		t.Fatalf("move = %d %s", r.Code, r.Body)
	}
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	if got, ok := x.gtd.moves[id].(gtd.Waiting); !ok || got.For != "Nino" || !got.ExpectedAt.Equal(time.Date(2026, 12, 20, 0, 0, 0, 0, tbilisi)) {
		t.Fatalf("decision = %+v, want the local day of the user", got)
	}
	move(map[string]any{"type": "next"}).wantProblem(t, http.StatusUnprocessableEntity, "invalid_decision")
	x.do("POST", "/api/v1/items/"+uuid.New().String()+"/move", x.token, map[string]any{"decision": map[string]any{"type": "someday"}}).
		wantProblem(t, http.StatusConflict, "not_open")
	x.do("POST", path+"/move", x.token, nil).wantProblem(t, http.StatusBadRequest, "bad_request")
}

func TestTrash(t *testing.T) {
	x := newAPIHarness(t)
	junk, kept := uuid.New(), uuid.New()
	trashedAt := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	x.gtd.items[junk] = gtd.Item{ID: junk, List: gtd.ListTrash, Content: "junk"}
	x.gtd.items[kept] = gtd.Item{ID: kept, List: gtd.ListInbox, Content: "kept"}
	x.gtd.lists[gtd.ListTrash] = []gtd.Entry{{ID: junk, Content: "junk", TrashedAt: trashedAt}}

	var page struct {
		Cards []struct {
			Content   string
			TrashedAt time.Time `json:"trashed_at"`
		}
		More bool
	}
	x.do("GET", "/api/v1/trash", x.token, nil).decode(t, &page)
	if len(page.Cards) != 1 || page.Cards[0].Content != "junk" || !page.Cards[0].TrashedAt.Equal(trashedAt) {
		t.Fatalf("trash = %+v", page)
	}
	x.do("GET", "/api/v1/trash?page=-1", x.token, nil).wantProblem(t, http.StatusUnprocessableEntity, "invalid_page")

	x.do("POST", "/api/v1/items/"+kept.String()+"/restore", x.token, nil).wantProblem(t, http.StatusConflict, "not_in_trash")
	if r := x.do("POST", "/api/v1/items/"+junk.String()+"/restore", x.token, nil); r.Code != http.StatusNoContent || x.gtd.items[junk].List != gtd.ListInbox {
		t.Fatalf("restore = %d, list %s", r.Code, x.gtd.items[junk].List)
	}

	x.do("DELETE", "/api/v1/items/"+kept.String(), x.token, nil).wantProblem(t, http.StatusConflict, "not_in_trash")
	x.gtd.items[junk] = gtd.Item{ID: junk, List: gtd.ListTrash, Content: "junk"}
	if r := x.do("DELETE", "/api/v1/items/"+junk.String(), x.token, nil); r.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", r.Code, r.Body)
	}
	if _, ok := x.gtd.items[junk]; ok {
		t.Fatal("the item was not deleted")
	}
}

func TestSetText(t *testing.T) {
	x := newAPIHarness(t)
	id := uuid.New()
	x.gtd.items[id] = gtd.Item{ID: id, List: gtd.ListInbox, Content: "call the bank about the card and the loan"}
	path := "/api/v1/items/" + id.String()

	if r := x.do("PUT", path+"/text", x.token, map[string]string{"content": "call the bank", "description": "card and loan"}); r.Code != http.StatusNoContent {
		t.Fatalf("set text = %d %s", r.Code, r.Body)
	}
	var item struct{ Content, Description string }
	x.do("GET", path, x.token, nil).decode(t, &item)
	if item.Content != "call the bank" || item.Description != "card and loan" {
		t.Fatalf("item = %+v", item)
	}
	x.do("PUT", path+"/text", x.token, map[string]string{"content": " "}).wantProblem(t, http.StatusUnprocessableEntity, "empty_content")
	x.do("PUT", "/api/v1/items/"+uuid.New().String()+"/text", x.token, map[string]string{"content": "x"}).wantProblem(t, http.StatusNotFound, "not_found")
}

func TestSetRecurrence(t *testing.T) {
	x := newAPIHarness(t)
	rent, note := uuid.New(), uuid.New()
	x.gtd.items[rent] = gtd.Item{ID: rent, List: gtd.ListCalendar, Content: "pay the rent"}
	x.gtd.items[note] = gtd.Item{ID: note, List: gtd.ListNotes, Content: "idea"}
	set := func(id uuid.UUID, rule string) result {
		return x.do("PUT", "/api/v1/items/"+id.String()+"/recurrence", x.token, map[string]string{"recurrence": rule})
	}
	if r := set(rent, "monthly"); r.Code != http.StatusNoContent || x.gtd.recurrence[rent] != "monthly" {
		t.Fatalf("set = %d, rule %q", r.Code, x.gtd.recurrence[rent])
	}
	for _, body := range []string{`{}`, `null`, `{"recurrence":null}`} {
		x.do("PUT", "/api/v1/items/"+rent.String()+"/recurrence", x.token, json.RawMessage(body)).wantProblem(t, http.StatusUnprocessableEntity, "invalid_recurrence")
		if x.gtd.recurrence[rent] != "monthly" {
			t.Fatalf("%s changed the rule", body)
		}
	}
	if r := set(rent, ""); r.Code != http.StatusNoContent || x.gtd.recurrence[rent] != "" {
		t.Fatalf("stop = %d, rule %q", r.Code, x.gtd.recurrence[rent])
	}
	set(rent, "yearly").wantProblem(t, http.StatusUnprocessableEntity, "invalid_recurrence")
	set(note, "daily").wantProblem(t, http.StatusConflict, "not_open")
}

func TestCalendarSpringGap(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	d := decisionJSON{DueOn: "2027-03-28", DueTime: "02:30", Recurrence: "daily"}
	if got, err := d.calendar(loc); err == nil {
		t.Errorf("accepted missing hour: %v", got)
	}
}

func TestDecisions(t *testing.T) {
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	ctxID := uuid.New()
	at := time.Date(2026, 12, 20, 14, 0, 0, 0, tbilisi)
	cases := []struct {
		json string
		want gtd.Decision
	}{
		{`{"type":"inbox"}`, gtd.Inbox{}},
		{`{"type":"trash"}`, gtd.Trash{}},
		{`{"type":"note"}`, gtd.Note{}},
		{`{"type":"someday"}`, gtd.Someday{}},
		{`{"type":"done_now"}`, gtd.DoneNow{}},
		{`{"type":"next","context_id":"` + ctxID.String() + `"}`, gtd.Next{ContextID: ctxID}},
		{`{"type":"waiting","waiting_for":"Nino"}`, gtd.Waiting{For: "Nino"}},
		{`{"type":"calendar","due_on":"2026-12-20","due_time":"14:00"}`, gtd.Calendar{DueAt: at}},
		{`{"type":"calendar","due_on":"2026-12-20"}`, gtd.Calendar{DueAt: time.Date(2026, 12, 20, 0, 0, 0, 0, tbilisi), AllDay: true}},
		{`{"type":"calendar","due_on":"2026-12-20","due_time":"14:00","recurrence":"weekly"}`, gtd.Calendar{DueAt: at, Recurrence: "weekly"}},
		{`{"type":"calendar","due_on":"2026-12-20","recurrence":"monthly"}`, gtd.Calendar{DueAt: time.Date(2026, 12, 20, 0, 0, 0, 0, tbilisi), AllDay: true, Recurrence: "monthly"}},
		{
			`{"type":"project","outcome":"new kitchen","plan":"","first_step":{"content":"call","context_id":"` + ctxID.String() + `"}}`,
			gtd.Project{Outcome: "new kitchen", FirstStep: "call", FirstContextID: ctxID},
		},
	}
	for _, c := range cases {
		var d decisionJSON
		if err := json.Unmarshal([]byte(c.json), &d); err != nil {
			t.Fatal(err)
		}
		got, err := d.decision(tbilisi)
		if err != nil || got != c.want {
			t.Errorf("%s: got %+v, %v; want %+v", c.json, got, err, c.want)
		}
	}
	for _, bad := range []string{
		`{"type":"bogus"}`, `{"type":"waiting"}`, `{"type":"waiting","waiting_for":"Nino","expected_on":"20.12"}`,
		`{"type":"calendar"}`, `{"type":"calendar","due_on":"2026-12-20","due_time":"25:00"}`, `{"type":"calendar","due_time":"10:00"}`,
		`{"type":"project","outcome":"x"}`, `{"type":"calendar","due_on":"2026-12-20","recurrence":"yearly"}`,
	} {
		var d decisionJSON
		if err := json.Unmarshal([]byte(bad), &d); err != nil {
			t.Fatal(err)
		}
		if _, err := d.decision(tbilisi); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
}

func TestComments(t *testing.T) {
	x := newAPIHarness(t)
	id := uuid.New()
	x.gtd.items[id] = gtd.Item{ID: id, List: gtd.ListInbox, Content: "trip"}
	path := "/api/v1/items/" + id.String() + "/comments"

	var added commentJSON
	r := x.do("POST", path, x.token, map[string]string{"body": "passport"})
	if r.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", r.Code, r.Body)
	}
	r.decode(t, &added)
	if added.Body != "passport" || added.EditedAt != nil {
		t.Fatalf("added = %+v", added)
	}
	x.do("POST", path, x.token, map[string]string{"body": " "}).wantProblem(t, http.StatusUnprocessableEntity, "empty_content")
	x.do("POST", "/api/v1/items/"+uuid.New().String()+"/comments", x.token, map[string]string{"body": "x"}).wantProblem(t, http.StatusNotFound, "not_found")

	var edited commentJSON
	x.do("PATCH", "/api/v1/comments/"+added.ID.String(), x.token, map[string]string{"body": "passport, tickets"}).decode(t, &edited)
	if edited.Body != "passport, tickets" || edited.EditedAt == nil {
		t.Fatalf("edited = %+v", edited)
	}
	x.do("PATCH", "/api/v1/comments/"+uuid.New().String(), x.token, map[string]string{"body": "x"}).wantProblem(t, http.StatusNotFound, "not_found")
	x.do("PATCH", "/api/v1/comments/not-a-uuid", x.token, map[string]string{"body": "x"}).wantProblem(t, http.StatusNotFound, "not_found")

	if r := x.do("DELETE", "/api/v1/comments/"+added.ID.String(), x.token, nil); r.Code != http.StatusNoContent || len(x.gtd.comments[id]) != 0 {
		t.Fatalf("delete = %d, left %v", r.Code, x.gtd.comments[id])
	}
	x.do("DELETE", "/api/v1/comments/"+added.ID.String(), x.token, nil).wantProblem(t, http.StatusNotFound, "not_found")
}

func TestTagsAndProperties(t *testing.T) {
	x := newAPIHarness(t)
	id := uuid.New()
	x.gtd.items[id] = gtd.Item{ID: id, List: gtd.ListInbox, Content: "trip"}
	path := "/api/v1/items/" + id.String()

	var tags struct{ Tags []string }
	x.do("PUT", path+"/tags", x.token, map[string]any{"tags": []string{"trip", "work"}}).decode(t, &tags)
	if len(tags.Tags) != 2 {
		t.Fatalf("tags = %v", tags.Tags)
	}
	x.do("PUT", path+"/tags", x.token, map[string]any{"tags": []string{"two words"}}).wantProblem(t, http.StatusUnprocessableEntity, "invalid_tag")
	x.do("PUT", "/api/v1/items/"+uuid.New().String()+"/tags", x.token, map[string]any{"tags": []string{}}).wantProblem(t, http.StatusNotFound, "not_found")

	var props struct{ Properties []propertyJSON }
	x.do("PUT", path+"/properties", x.token, map[string]any{"properties": []propertyJSON{{Key: "area", Value: "Work"}}}).decode(t, &props)
	if len(props.Properties) != 1 || props.Properties[0] != (propertyJSON{Key: "area", Value: "Work"}) {
		t.Fatalf("properties = %v", props.Properties)
	}
	x.do("PUT", path+"/properties", x.token, map[string]any{"properties": []propertyJSON{{Value: "x"}}}).wantProblem(t, http.StatusUnprocessableEntity, "invalid_property")

	var item struct {
		Tags       []string
		Properties []propertyJSON
	}
	x.do("GET", path, x.token, nil).decode(t, &item)
	if len(item.Tags) != 2 || len(item.Properties) != 1 {
		t.Fatalf("item = %+v", item)
	}
}

func TestBoardFilter(t *testing.T) {
	x := newAPIHarness(t)
	home := uuid.New()
	query := url.Values{
		"time_by": {"due"}, "from": {"2026-12-01"}, "to": {"2026-12-31"},
		"source": {"media,forwarded"}, "context": {home.String()}, "tag": {"work,trip"},
		"prop": {"area:Work", "link:https://x"}, "q": {"milk"}, "has": {"media,comments"},
	}
	if r := x.do("GET", "/api/v1/board?"+query.Encode(), x.token, nil); r.Code != http.StatusOK {
		t.Fatalf("board = %d %s", r.Code, r.Body)
	}
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	f := x.gtd.filter
	if f.TimeBy != gtd.ByDue || !f.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, tbilisi)) || !f.To.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, tbilisi)) {
		t.Errorf("period = %s %v..%v, want the user's local days, to inclusive", f.TimeBy, f.From, f.To)
	}
	if !slices.Equal(f.Sources, []string{"media", "forwarded"}) || !slices.Equal(f.ContextIDs, []uuid.UUID{home}) || !slices.Equal(f.Tags, []string{"work", "trip"}) {
		t.Errorf("lists = %v %v %v", f.Sources, f.ContextIDs, f.Tags)
	}
	if !slices.Equal(f.Properties, []gtd.Property{{Key: "area", Value: "Work"}, {Key: "link", Value: "https://x"}}) {
		t.Errorf("properties = %v", f.Properties)
	}
	if f.Query != "milk" || !f.HasMedia || !f.HasComments {
		t.Errorf("filter = %+v", f)
	}

	x.do("GET", "/api/v1/board", x.token, nil)
	if !reflect.DeepEqual(x.gtd.filter, gtd.Filter{}) {
		t.Errorf("no query: filter = %+v, want none", x.gtd.filter)
	}
	for _, bad := range []string{"from=12/01/2026", "has=photos", "context=home", "prop=area"} {
		x.do("GET", "/api/v1/board?"+bad, x.token, nil).wantProblem(t, http.StatusUnprocessableEntity, "invalid_filter")
	}
}

// fakeSync pulls for its connected users.
type fakeSync struct {
	connected map[uuid.UUID]bool
	pulled    []uuid.UUID
}

func (s *fakeSync) PullNow(_ context.Context, userID uuid.UUID) error {
	if !s.connected[userID] {
		return google.ErrNotConnected
	}
	s.pulled = append(s.pulled, userID)
	return nil
}

func TestCalendarSync(t *testing.T) {
	x := newAPIHarness(t)
	var me struct {
		GoogleCalendar bool `json:"google_calendar"`
	}
	x.do("GET", "/api/v1/me", x.token, nil).decode(t, &me)
	if me.GoogleCalendar {
		t.Fatal("me says Google Calendar is on without a sync")
	}
	x.do("POST", "/api/v1/calendar/sync", x.token, nil).wantProblem(t, http.StatusNotFound, "google_off")

	sync := &fakeSync{connected: map[uuid.UUID]bool{}}
	x.srv.calendar = sync
	x.do("GET", "/api/v1/me", x.token, nil).decode(t, &me)
	if !me.GoogleCalendar {
		t.Fatal("me says Google Calendar is off")
	}
	x.do("POST", "/api/v1/calendar/sync", x.token, nil).wantProblem(t, http.StatusConflict, "google_not_connected")

	sync.connected[x.owner] = true
	if r := x.do("POST", "/api/v1/calendar/sync", x.token, nil); r.Code != http.StatusNoContent || len(sync.pulled) != 1 || sync.pulled[0] != x.owner {
		t.Fatalf("sync = %d %s, pulled %v", r.Code, r.Body, sync.pulled)
	}
}
