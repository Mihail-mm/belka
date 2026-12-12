// Package voice transcribes captured voice messages.
package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// maxVoiceBytes is Telegram's download limit for bots; OpenAI accepts up to 25 MB.
const maxVoiceBytes = 20_000_000

// OpenAI transcribes audio with the OpenAI transcription API.
type OpenAI struct {
	apiKey string
	client *http.Client
}

// NewOpenAI returns a transcriber using apiKey.
func NewOpenAI(apiKey string) *OpenAI {
	return &OpenAI{apiKey: apiKey, client: &http.Client{Timeout: 2 * time.Minute}}
}

// Transcribe implements Transcriber.
func (t *OpenAI) Transcribe(ctx context.Context, audio io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(audio, maxVoiceBytes+1))
	if err != nil {
		return "", fmt.Errorf("read voice audio: %w", err)
	}
	if len(data) == 0 || len(data) > maxVoiceBytes {
		return "", fmt.Errorf("voice audio size is outside the supported range")
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("model", "gpt-transcribe"); err != nil {
		return "", fmt.Errorf("write transcription model: %w", err)
	}
	if err := form.WriteField("response_format", "json"); err != nil {
		return "", fmt.Errorf("write transcription response format: %w", err)
	}
	part, err := form.CreateFormFile("file", "voice.ogg")
	if err != nil {
		return "", fmt.Errorf("create audio form part: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", fmt.Errorf("write audio form part: %w", err)
	}
	if err := form.Close(); err != nil {
		return "", fmt.Errorf("close transcription form: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/audio/transcriptions", &body)
	if err != nil {
		return "", fmt.Errorf("create transcription request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+t.apiKey)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := t.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("call OpenAI transcription API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read OpenAI transcription response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("OpenAI transcription returned HTTP %d: %s", resp.StatusCode, responseBody)
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return "", fmt.Errorf("decode OpenAI transcription response: %w", err)
	}
	if strings.TrimSpace(result.Text) == "" {
		return "", fmt.Errorf("OpenAI returned an empty transcript")
	}
	return strings.TrimSpace(result.Text), nil
}
