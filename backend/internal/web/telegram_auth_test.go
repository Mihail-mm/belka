package web

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testToken = "123456:test-bot-token"

var authNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// signFields adds the hash Telegram would compute with secret.
func signFields(fields map[string]string, secret []byte) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+fields[k])
	}
	fields["hash"] = hex.EncodeToString(hmacSHA256(secret, []byte(strings.Join(lines, "\n"))))
}

func initData(authDate time.Time, user string) string {
	fields := map[string]string{
		"auth_date": strconv.FormatInt(authDate.Unix(), 10),
		"query_id":  "AAH",
		"user":      user,
	}
	signFields(fields, hmacSHA256([]byte("WebAppData"), []byte(testToken)))
	values := url.Values{}
	for k, v := range fields {
		values.Set(k, v)
	}
	return values.Encode()
}

func TestCheckInitData(t *testing.T) {
	good := initData(authNow.Add(-time.Hour), `{"id":42,"first_name":"Ann"}`)
	if id, err := checkInitData(good, testToken, authNow); err != nil || id != 42 {
		t.Fatalf("valid init data: id %d, err %v", id, err)
	}

	tampered := strings.Replace(good, "Ann", "Bob", 1)
	expired := initData(authNow.Add(-25*time.Hour), `{"id":42}`)
	noUser := initData(authNow, `{}`)
	for name, data := range map[string]string{"tampered": tampered, "expired": expired, "no user": noUser, "empty": ""} {
		if _, err := checkInitData(data, testToken, authNow); err == nil {
			t.Errorf("%s init data was accepted", name)
		}
	}
	if _, err := checkInitData(good, "999:other-bot", authNow); err == nil {
		t.Error("init data of another bot was accepted")
	}
}

func widgetFields(authDate time.Time) map[string]string {
	fields := map[string]string{
		"id": "42", "first_name": "Ann", "username": "ann",
		"auth_date": strconv.FormatInt(authDate.Unix(), 10),
	}
	secret := sha256.Sum256([]byte(testToken))
	signFields(fields, secret[:])
	return fields
}

func TestCheckWidget(t *testing.T) {
	if id, err := checkWidget(widgetFields(authNow), testToken, authNow); err != nil || id != 42 {
		t.Fatalf("valid widget data: id %d, err %v", id, err)
	}
	tampered := widgetFields(authNow)
	tampered["id"] = "43"
	if _, err := checkWidget(tampered, testToken, authNow); err == nil {
		t.Error("tampered widget data was accepted")
	}
	if _, err := checkWidget(widgetFields(authNow.Add(-25*time.Hour)), testToken, authNow); err == nil {
		t.Error("expired widget data was accepted")
	}
	// The Mini App's key is different: its data must not pass as the widget's.
	webApp := map[string]string{"id": "42", "auth_date": strconv.FormatInt(authNow.Unix(), 10)}
	signFields(webApp, hmacSHA256([]byte("WebAppData"), []byte(testToken)))
	if _, err := checkWidget(webApp, testToken, authNow); err == nil {
		t.Error("data signed with the Mini App key passed as widget data")
	}
}
