package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"bokforing/users"
)

type capturedRecord struct {
	level slog.Level
	msg   string
	attrs map[string]any
}

type captureSlogHandler struct {
	mu      sync.Mutex
	records []capturedRecord
}

func (h *captureSlogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureSlogHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]any)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, capturedRecord{
		level: r.Level,
		msg:   r.Message,
		attrs: attrs,
	})
	h.mu.Unlock()
	return nil
}
func (h *captureSlogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureSlogHandler) WithGroup(string) slog.Handler      { return h }

func withCapturedSlog(t *testing.T) *captureSlogHandler {
	t.Helper()
	h := &captureSlogHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return h
}

func withTestUser(req *http.Request, id string) *http.Request {
	return req.WithContext(users.WithUser(req.Context(), &users.User{ID: id, Email: id + "@example.com"}))
}

func TestClientLogs_Unauthorized(t *testing.T) {
	handler := newClientLogsHandler(newClientLogUserLimiter(clientLogRateInterval, clientLogRateBurst))
	body := `{"entries":[{"level":"error","event":"e","message":"m"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/client-logs", strings.NewReader(body))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestClientLogs_ValidBatchAndSanitization(t *testing.T) {
	captured := withCapturedSlog(t)
	handler := newClientLogsHandler(newClientLogUserLimiter(clientLogRateInterval, clientLogRateBurst))

	longSwedish := strings.Repeat("åäö", 120) // 360 runes
	payload := clientLogsRequest{
		Entries: []clientLogEntry{
			{
				Level:     "error",
				Event:     "Init\r\nSpoof",
				Message:   "Fel i bokföring\r\ninjected line\t" + longSwedish,
				Device:    "Chrome\non Linux",
				Route:     "/app/transactions\r\nX",
				Timestamp: 1700000000000,
			},
			{
				Level:   "critical", // unknown level must downgrade to WARN
				Event:   "UnknownLevel",
				Message: "Återställt meddelande",
				Device:  "Firefox on macOS",
			},
		},
	}
	raw, _ := json.Marshal(payload)

	req := withTestUser(httptest.NewRequest(http.MethodPost, "/api/v1/client-logs", bytes.NewReader(raw)), "user-123")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d body=%q", rec.Code, rec.Body.String())
	}

	if len(captured.records) != 2 {
		t.Fatalf("expected 2 slog records, got %d", len(captured.records))
	}

	rec0 := captured.records[0]
	if rec0.level != slog.LevelError {
		t.Errorf("record 0 level: want ERROR, got %v", rec0.level)
	}
	if rec0.msg != clientLogMessageText {
		t.Errorf("record 0 msg: want %q, got %q", clientLogMessageText, rec0.msg)
	}
	if rec0.attrs["source"] != clientLogSourceValue {
		t.Errorf("record 0 source: want %q, got %v", clientLogSourceValue, rec0.attrs["source"])
	}
	if rec0.attrs["user_id"] != "user-123" {
		t.Errorf("record 0 user_id: want user-123, got %v", rec0.attrs["user_id"])
	}
	if rec0.attrs["event"] != "Init  Spoof" {
		t.Errorf("record 0 event not sanitized: %q", rec0.attrs["event"])
	}
	clientMsg, _ := rec0.attrs["client_message"].(string)
	if strings.ContainsAny(clientMsg, "\r\n\t") {
		t.Errorf("record 0 client_message contains control chars: %q", clientMsg)
	}
	if !utf8.ValidString(clientMsg) {
		t.Errorf("record 0 client_message is invalid UTF-8: %q", clientMsg)
	}
	if utf8.RuneCountInString(clientMsg) > clientLogMaxMessageLen {
		t.Errorf("record 0 client_message exceeds max runes: %d", utf8.RuneCountInString(clientMsg))
	}
	if rec0.attrs["route"] != "/app/transactions  X" {
		t.Errorf("record 0 route unexpected: %q", rec0.attrs["route"])
	}
	if rec0.attrs["device"] != "Chrome on Linux" {
		t.Errorf("record 0 device unexpected: %q", rec0.attrs["device"])
	}
	if rec0.attrs["client_ts"] != int64(1700000000000) {
		t.Errorf("record 0 client_ts unexpected: %v", rec0.attrs["client_ts"])
	}

	rec1 := captured.records[1]
	if rec1.level != slog.LevelWarn {
		t.Errorf("record 1 (unknown level) want WARN, got %v", rec1.level)
	}
	if _, hasRoute := rec1.attrs["route"]; hasRoute {
		t.Errorf("record 1 should omit empty route")
	}
}

func TestClientLogs_ValidationErrors(t *testing.T) {
	handler := newClientLogsHandler(newClientLogUserLimiter(clientLogRateInterval, clientLogRateBurst))

	tooMany := make([]clientLogEntry, clientLogMaxBatchSize+1)
	for i := range tooMany {
		tooMany[i] = clientLogEntry{Level: "warn", Event: "e", Message: "m"}
	}
	tooManyRaw, _ := json.Marshal(clientLogsRequest{Entries: tooMany})

	oversized := `{"entries":[{"level":"warn","event":"e","message":"` + strings.Repeat("a", clientLogMaxBodyBytes+100) + `"}]}`

	cases := []struct {
		name string
		body string
		want int
	}{
		{"malformed json", `{bad`, http.StatusBadRequest},
		{"empty batch", `{"entries":[]}`, http.StatusBadRequest},
		{"too many entries", string(tooManyRaw), http.StatusBadRequest},
		{"oversized body", oversized, http.StatusRequestEntityTooLarge},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := withTestUser(httptest.NewRequest(http.MethodPost, "/api/v1/client-logs", strings.NewReader(tc.body)), "user-val")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("%s: want %d, got %d (body=%q)", tc.name, tc.want, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestClientLogs_PerUserRateLimit(t *testing.T) {
	captured := withCapturedSlog(t)
	limiter := newClientLogUserLimiter(time.Minute, clientLogRateBurst)
	fixedNow := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	limiter.nowFn = func() time.Time { return fixedNow }
	handler := newClientLogsHandler(limiter)

	entries := make([]clientLogEntry, clientLogRateBurst)
	for i := range entries {
		entries[i] = clientLogEntry{Level: "warn", Event: "ev", Message: "msg"}
	}
	raw, _ := json.Marshal(clientLogsRequest{Entries: entries})

	// First request consumes full burst of 15 entries
	req1 := withTestUser(httptest.NewRequest(http.MethodPost, "/api/v1/client-logs", bytes.NewReader(raw)), "user-rl")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for burst request, got %d", rec1.Code)
	}
	if len(captured.records) != clientLogRateBurst {
		t.Fatalf("expected %d records, got %d", clientLogRateBurst, len(captured.records))
	}

	// Second request immediately after should be throttled with 429
	req2 := withTestUser(httptest.NewRequest(http.MethodPost, "/api/v1/client-logs", strings.NewReader(`{"entries":[{"level":"error","event":"ev","message":"throttled"}]}`)), "user-rl")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when rate limited, got %d", rec2.Code)
	}
	if rec2.Header().Get("Retry-After") == "" {
		t.Errorf("expected Retry-After header on 429")
	}

	// Different user is unaffected
	req3 := withTestUser(httptest.NewRequest(http.MethodPost, "/api/v1/client-logs", strings.NewReader(`{"entries":[{"level":"error","event":"ev","message":"other user"}]}`)), "user-other")
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for other user, got %d", rec3.Code)
	}
}
