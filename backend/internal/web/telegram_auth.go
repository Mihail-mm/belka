package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// maxAuthAge is how old signed Telegram login data may be: a stolen copy stops working after it.
const maxAuthAge = 24 * time.Hour

var errBadSignature = errors.New("telegram login data is not signed by the bot")

// checkInitData verifies the initData a Telegram Mini App gets and returns the user's
// Telegram ID (https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app).
func checkInitData(initData, botToken string, now time.Time) (int64, error) {
	values, err := url.ParseQuery(initData)
	if err != nil {
		return 0, fmt.Errorf("parse init data: %w", err)
	}
	fields := map[string]string{}
	for k, v := range values {
		fields[k] = v[0]
	}
	if err := checkSigned(fields, hmacSHA256([]byte("WebAppData"), []byte(botToken)), now); err != nil {
		return 0, err
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(fields["user"]), &user); err != nil || user.ID == 0 {
		return 0, errors.New("init data has no user")
	}
	return user.ID, nil
}

// checkWidget verifies what the Telegram Login Widget passes to the page and returns
// the user's Telegram ID (https://core.telegram.org/widgets/login#checking-authorization).
func checkWidget(fields map[string]string, botToken string, now time.Time) (int64, error) {
	secret := sha256.Sum256([]byte(botToken))
	if err := checkSigned(fields, secret[:], now); err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(fields["id"], 10, 64)
	if err != nil {
		return 0, errors.New("login data has no user id")
	}
	return id, nil
}

// checkSigned checks the hash over all the other fields, "key=value" lines in key
// order, and that auth_date is recent.
func checkSigned(fields map[string]string, secret []byte, now time.Time) error {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+fields[k])
	}
	want := hmacSHA256(secret, []byte(strings.Join(lines, "\n")))
	got, err := hex.DecodeString(fields["hash"])
	if err != nil || !hmac.Equal(got, want) {
		return errBadSignature
	}
	authDate, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return errors.New("telegram login data has no auth_date")
	}
	if now.Sub(time.Unix(authDate, 0)) > maxAuthAge {
		return errors.New("telegram login data has expired")
	}
	return nil
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}
