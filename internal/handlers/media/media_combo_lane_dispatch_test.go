package media

import (
	"bytes"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/db"
)

func TestSTTComboErrorParts(t *testing.T) {
	for _, tt := range []struct {
		name    string
		err     error
		message string
		status  int
	}{
		{"wrapped live", fmt.Errorf("wrapped: %w", liveErrf(http.StatusGatewayTimeout, "live timeout")), "live timeout", http.StatusGatewayTimeout},
		{"wrapped codex", fmt.Errorf("wrapped: %w", codexSTTFailure(http.StatusRequestEntityTooLarge, "audio too large")), "audio too large", http.StatusRequestEntityTooLarge},
		{"untyped", errors.New("failure"), "failure", http.StatusBadGateway},
	} {
		t.Run(tt.name, func(t *testing.T) {
			message, status := sttComboErrorParts(tt.err)
			if message != tt.message || status != tt.status {
				t.Fatalf("got (%q, %d), want (%q, %d)", message, status, tt.message, tt.status)
			}
		})
	}
}

// The combo lane must dispatch the same dedicated uc-web image lane as the
// direct lane, not fall through to the generic forwarder that cannot reach it.
func TestHandleImagesComboDispatchesUcWebLane(t *testing.T) {
	database, cleanup := setupMultimodalTestDB(t)
	defer cleanup()

	if _, err := database.Exec(`CREATE TABLE IF NOT EXISTS combos (
		id TEXT PRIMARY KEY,
		name TEXT UNIQUE NOT NULL,
		kind TEXT,
		models TEXT NOT NULL,
		strategy TEXT DEFAULT 'fallback',
		createdAt TEXT NOT NULL,
		updatedAt TEXT NOT NULL,
		matchRules TEXT DEFAULT '',
		customPrompt TEXT DEFAULT ''
	)`); err != nil {
		t.Fatalf("create combos table: %v", err)
	}

	repo := db.NewRepo(database)
	if err := repo.CreateCombo("uc-combo", "uc-combo", "image", `["uc-web/not-a-model"]`, "fallback", ""); err != nil {
		t.Fatalf("seed combo: %v", err)
	}

	handler := newTestMediaHandler(repo)
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"uc-combo","prompt":"a cat"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handler.HandleImages(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Unknown UC image model") {
		t.Fatalf("status = %d, want the uc-web lane to answer; got: %s", rec.Code, rec.Body.String())
	}

	if err := repo.CreateCombo("uc-fallback", "uc-fallback", "image", `["uc-web/not-a-model","openai/dall-e-3"]`, "fallback", ""); err != nil {
		t.Fatalf("seed fallback combo: %v", err)
	}
	fallbackReq := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"uc-fallback","prompt":"a cat"}`))
	fallbackRec := httptest.NewRecorder()
	handler.HandleImages(fallbackRec, fallbackReq)
	if fallbackRec.Code != http.StatusBadGateway || !strings.Contains(fallbackRec.Body.String(), "no connection for openai") {
		t.Fatalf("fallback status = %d, body = %s; want 502 and final connection error", fallbackRec.Code, fallbackRec.Body.String())
	}

	t.Run("transcription typed errors", func(t *testing.T) {
		if _, err := database.Exec(`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES ('cx-stt', 'codex', 'oauth', 'Codex', 1, 1, '{"apiKey":"test-token"}', '2026-01-01', '2026-01-01')`); err != nil {
			t.Fatal(err)
		}
		tests := []struct{ name, model, message string }{
			{"live", "gemini/gemini-2.5-flash-native-audio-preview-09-17", "missing required field: file"},
			{"codex", "codex/transcribe", "A non-empty audio file is required"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				models, err := json.Marshal([]string{tt.model})
				if err != nil {
					t.Fatal(err)
				}
				name := "stt-" + tt.name
				if err := repo.CreateCombo(name, name, "audioTranscription", string(models), "fallback", ""); err != nil {
					t.Fatal(err)
				}
				var body bytes.Buffer
				mw := multipart.NewWriter(&body)
				if err := mw.WriteField("model", name); err != nil {
					t.Fatal(err)
				}
				if err := mw.Close(); err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(body.Bytes()))
				req.Header.Set("Content-Type", mw.FormDataContentType())
				rec := httptest.NewRecorder()
				handler.forwardMediaRequest(rec, req, body.Bytes(), "", "/v1/audio/transcriptions")
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tt.message) {
					t.Fatalf("status = %d, body = %s; want 400 and %q", rec.Code, rec.Body.String(), tt.message)
				}
			})
		}
	})

	if err := repo.CreateCombo("uc-video-combo", "uc-video-combo", "video", `["uc-web/not-a-model"]`, "fallback", ""); err != nil {
		t.Fatalf("seed video combo: %v", err)
	}
	videoReq := httptest.NewRequest(http.MethodPost, "/v1/videos/generations", strings.NewReader(`{"model":"uc-video-combo","prompt":"a cat"}`))
	videoReq.Header.Set("Content-Type", "application/json")
	videoRec := httptest.NewRecorder()
	handler.forwardMediaRequest(videoRec, videoReq, []byte(`{"model":"uc-video-combo","prompt":"a cat"}`), "", "/v1/videos/generations")
	if videoRec.Code != http.StatusBadRequest || !strings.Contains(videoRec.Body.String(), "Unknown UC video model") {
		t.Fatalf("video status = %d, body = %s; want UC 400", videoRec.Code, videoRec.Body.String())
	}
}
