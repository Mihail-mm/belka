package telegram

import (
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"
)

// encodeID packs a UUID into 22 characters, so that two IDs fit into
// Telegram's 64-byte callback_data (a UUID string is 36 characters).
func encodeID(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeID(s string) (uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return uuid.Nil, fmt.Errorf("decode id %q: %w", s, err)
	}
	return uuid.FromBytes(b)
}
