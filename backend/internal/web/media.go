package web

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

// mediaURLTTL is how long a media link given to the board works.
const mediaURLTTL = time.Hour

// mediaSigner signs media links: <img> and <video> cannot send the bearer token, so
// a link carries the proof that it was given to its user. The key lives only in
// memory, so links die with the process; the board just reloads them.
type mediaSigner struct{ key []byte }

func newMediaSigner() (*mediaSigner, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return &mediaSigner{key: key}, nil
}

// url links to the n-th photo or video of the item, or to its thumbnail.
func (s *mediaSigner) url(userID, itemID uuid.UUID, n int, thumb bool, now time.Time) string {
	exp := now.Add(mediaURLTTL).Unix()
	path := fmt.Sprintf("/api/v1/media/%s/%s/%d", userID, itemID, n)
	link := fmt.Sprintf("%s?exp=%d&sig=%s", path, exp, s.sign(path, thumb, exp))
	if thumb {
		link += "&thumb=1"
	}
	return link
}

func (s *mediaSigner) sign(path string, thumb bool, exp int64) string {
	payload := fmt.Sprintf("%s|%t|%d", path, thumb, exp)
	return base64.RawURLEncoding.EncodeToString(hmacSHA256(s.key, []byte(payload)))
}

func (s *mediaSigner) valid(path string, thumb bool, exp int64, sig string, now time.Time) bool {
	return now.Unix() <= exp && hmac.Equal([]byte(sig), []byte(s.sign(path, thumb, exp)))
}

// contentType of what Telegram keeps: photos and thumbnails are JPEG, videos MP4.
func contentType(kind string, thumb bool) string {
	if kind == gtd.MediaVideo && !thumb {
		return "video/mp4"
	}
	return "image/jpeg"
}

// serveMedia streams a photo, video or thumbnail from Telegram. Range requests go
// through, so a video can be seeked.
func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	userID, err1 := uuid.Parse(r.PathValue("user"))
	itemID, err2 := uuid.Parse(r.PathValue("item"))
	n, err3 := strconv.Atoi(r.PathValue("n"))
	exp, err4 := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	thumb := r.URL.Query().Get("thumb") == "1"
	if err := errors.Join(err1, err2, err3, err4); err != nil ||
		!s.media.valid(r.URL.Path, thumb, exp, r.URL.Query().Get("sig"), s.now()) {
		problem(w, http.StatusForbidden, "bad_media_link", "The media link is invalid or expired.")
		return
	}
	media, err := s.gtd.Media(r.Context(), userID, itemID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n < 0 || n >= len(media) || (thumb && media[n].ThumbFileID == "") {
		problem(w, http.StatusNotFound, "not_found", "No such media.")
		return
	}
	fileID := media[n].FileID
	if thumb {
		fileID = media[n].ThumbFileID
	}
	s.streamFile(w, r, fileID, contentType(media[n].Kind, thumb))
}

func (s *Server) streamFile(w http.ResponseWriter, r *http.Request, fileID, mime string) {
	link, tooBig, err := s.telegram.FileLink(r.Context(), fileID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if tooBig {
		problem(w, http.StatusRequestEntityTooLarge, "file_too_large", "Telegram lets bots download files up to 20 MB.")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, link, nil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := s.files.Do(req)
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err // the URL holds the bot token: keep it out of the log
	}
	if err != nil {
		s.fail(w, r, fmt.Errorf("download telegram file: %w", err))
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		s.fail(w, r, fmt.Errorf("download telegram file: HTTP %d", resp.StatusCode))
		return
	}
	for _, h := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body) // the viewer may stop reading midway, e.g. when seeking
}
