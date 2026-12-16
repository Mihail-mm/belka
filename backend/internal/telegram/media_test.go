package telegram

import (
	"slices"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

var photo = gtd.Media{Kind: gtd.MediaPhoto, FileID: "photo-file"}

func (x *harness) message(m gtd.Message) Response {
	return x.must(x.h.Message(x.t.Context(), tgUser, m))
}

func TestMediaNeedsRegistration(t *testing.T) {
	x := newHarness(t)
	wantText(t, last(x.message(gtd.Message{Content: "receipt", Media: &photo, MessageID: 1})), i18n.StartFirst)
}

func TestPhotoWithCaptionIsCaptured(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := x.message(gtd.Message{Content: "receipt", Media: &photo, MessageID: 1})
	wantText(t, last(r), en(i18n.Captured))
	if last(r).CaptionFor != uuid.Nil {
		t.Fatal("a captioned photo must not ask for a caption")
	}
}

func TestPhotoWithoutCaptionWaitsForOne(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := x.message(gtd.Message{Media: &photo, MessageID: 1})
	wantText(t, last(r), en(i18n.AskCaption))
	if last(r).CaptionFor == uuid.Nil {
		t.Fatal("the caption question must name the item")
	}
	wantText(t, last(x.inbox()), en(i18n.InboxEmpty))

	wantText(t, last(x.answer("receipt")), en(i18n.Captured))
	r = x.inbox()
	if len(r.Send) != 2 || !slices.Equal(r.Send[0].Media, []gtd.Media{photo}) {
		t.Fatalf("want the photo, then the card; got %+v", r.Send)
	}
	wantText(t, r.Send[1], "receipt")
	wantText(t, r.Send[1], en(i18n.QActionable))
}

func TestAlbumBecomesOneItem(t *testing.T) {
	x := newHarness(t)
	x.registered()
	video := gtd.Media{Kind: gtd.MediaVideo, FileID: "video-file"}
	wantText(t, last(x.message(gtd.Message{Content: "trip", Media: &photo, MessageID: 1, MediaGroupID: "g"})), en(i18n.Captured))
	if r := x.message(gtd.Message{Media: &video, MessageID: 2, MediaGroupID: "g"}); len(r.Send) != 0 || r.Replace != nil {
		t.Fatalf("a later message of the album got an answer: %+v", r)
	}
	r := x.inbox()
	if len(r.Send) != 2 || !slices.Equal(r.Send[0].Media, []gtd.Media{photo, video}) {
		t.Fatalf("want the whole album, then the card; got %+v", r.Send)
	}
}

func TestForwardedMessageShowsItsSource(t *testing.T) {
	x := newHarness(t)
	x.registered()
	forward := gtd.Forward{From: "Go News", URL: "https://t.me/gonews/7"}
	wantText(t, last(x.message(gtd.Message{Content: "Go 1.30 is out", MessageID: 1, Forward: forward})), en(i18n.Captured))

	card := last(x.inbox())
	wantText(t, card, "Go 1.30 is out\n\n↪ Go News\nhttps://t.me/gonews/7")
	wantText(t, card, en(i18n.QActionable))
}

func TestClarifySendsTheNextItemsMediaFirst(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	x.capture(u, "first")
	x.message(gtd.Message{Content: "receipt", Media: &photo, MessageID: 1})

	r := x.press(last(x.inbox()), en(i18n.No)) // not actionable
	r = x.press(last(r), en(i18n.Yes))         // useful → notes
	if len(r.Send) != 2 || !slices.Equal(r.Send[0].Media, []gtd.Media{photo}) {
		t.Fatalf("want the photo, then the next card; got %+v", r.Send)
	}
	wantText(t, r.Send[1], "receipt")
}

func TestListShowsMediaButton(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.put(gtd.ListSomeday, "plain", gtd.Entry{})
	id := x.gtd.put(gtd.ListSomeday, "receipt", gtd.Entry{Cover: &photo})
	x.gtd.items[id].media = []gtd.Media{photo}

	list := last(x.browse(viewSomeday))
	wantText(t, list, "2. 🖼 receipt")
	wantNoText(t, list, "🖼 plain")
	r := x.press(list, "🖼 2")
	if len(r.Send) != 2 || !slices.Equal(r.Send[0].Media, []gtd.Media{photo}) {
		t.Fatalf("want the photo, then the text; got %+v", r.Send)
	}
	wantText(t, r.Send[1], "receipt")
}

func TestMediaButtonOfADeletedItem(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := x.must(x.h.Callback(x.t.Context(), tgUser, showMediaPrefix+encodeID(uuid.New())))
	wantText(t, last(r), en(i18n.ItemGone))
}

func TestReminderSendsMediaFirst(t *testing.T) {
	r := scheduler.Reminder{
		Kind: scheduler.KindItemDue, Locale: i18n.EN, Timezone: "UTC", ItemContent: "receipt",
		DueAt: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC), Media: []gtd.Media{photo},
	}
	replies, err := notification(r, r.DueAt)
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 2 || !slices.Equal(replies[0].Media, []gtd.Media{photo}) {
		t.Fatalf("want the photo, then the reminder; got %+v", replies)
	}
	wantText(t, replies[1], "receipt")

	r.Media = nil
	if replies, _ := notification(r, r.DueAt); len(replies) != 1 {
		t.Fatalf("a reminder without media is one message, got %+v", replies)
	}
}

func TestForwardOf(t *testing.T) {
	cases := []struct {
		name   string
		origin models.MessageOrigin
		want   gtd.Forward
	}{
		{"user", models.MessageOrigin{Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{
			SenderUser: models.User{FirstName: "Ann", LastName: "Lee", Username: "ann"},
		}}, gtd.Forward{From: "Ann Lee (@ann)"}},
		{"user without username", models.MessageOrigin{Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{
			SenderUser: models.User{FirstName: "Ann"},
		}}, gtd.Forward{From: "Ann"}},
		{"hidden user", models.MessageOrigin{Type: models.MessageOriginTypeHiddenUser, MessageOriginHiddenUser: &models.MessageOriginHiddenUser{
			SenderUserName: "Bob",
		}}, gtd.Forward{From: "Bob"}},
		{"chat", models.MessageOrigin{Type: models.MessageOriginTypeChat, MessageOriginChat: &models.MessageOriginChat{
			SenderChat: models.Chat{Title: "Team"},
		}}, gtd.Forward{From: "Team"}},
		{"public channel", models.MessageOrigin{Type: models.MessageOriginTypeChannel, MessageOriginChannel: &models.MessageOriginChannel{
			Chat: models.Chat{Title: "Go News", Username: "gonews"}, MessageID: 7,
		}}, gtd.Forward{From: "Go News", URL: "https://t.me/gonews/7"}},
		{"private channel", models.MessageOrigin{Type: models.MessageOriginTypeChannel, MessageOriginChannel: &models.MessageOriginChannel{
			Chat: models.Chat{Title: "Secret"}, MessageID: 7,
		}}, gtd.Forward{From: "Secret"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := forwardOf(&c.origin); got != c.want {
				t.Fatalf("forwardOf = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMediaMessageKeepsTheLargestPhoto(t *testing.T) {
	msg := &models.Message{
		ID: 5, Caption: "receipt", MediaGroupID: "g",
		Photo: []models.PhotoSize{{FileID: "small"}, {FileID: "large"}},
	}
	got := mediaMessage(msg)
	if *got.Media != (gtd.Media{Kind: gtd.MediaPhoto, FileID: "large"}) || got.Content != "receipt" || got.MessageID != 5 || got.MediaGroupID != "g" {
		t.Fatalf("mediaMessage = %+v (media %+v)", got, got.Media)
	}

	got = mediaMessage(&models.Message{ID: 6, Video: &models.Video{FileID: "clip", Thumbnail: &models.PhotoSize{FileID: "clip-thumb"}}})
	if *got.Media != (gtd.Media{Kind: gtd.MediaVideo, FileID: "clip", ThumbFileID: "clip-thumb"}) {
		t.Fatalf("video media = %+v", got.Media)
	}
}
