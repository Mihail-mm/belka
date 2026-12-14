package google

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func newKey(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func TestCipherRoundTrip(t *testing.T) {
	c, err := NewCipher(newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := c.Seal("1//refresh-token")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Open(sealed)
	if err != nil || got != "1//refresh-token" {
		t.Fatalf("Open = %q, %v", got, err)
	}
}

func TestCipherRejectsChangedOrForeignData(t *testing.T) {
	c, err := NewCipher(newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := c.Seal("secret")
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]byte(nil), sealed...)
	changed[len(changed)-1] ^= 1
	if _, err := c.Open(changed); err == nil {
		t.Error("Open accepted changed data")
	}
	other, err := NewCipher(newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(sealed); err == nil {
		t.Error("Open accepted data sealed with another key")
	}
}

func TestNewCipherRejectsBadKeys(t *testing.T) {
	for _, key := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if _, err := NewCipher(key); err == nil {
			t.Errorf("NewCipher(%q) accepted a bad key", key)
		}
	}
}
