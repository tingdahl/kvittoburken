package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"bokforing/common"
	"bokforing/users"

	"golang.org/x/time/rate"
)

const (
	clientLogsRoute          = "POST /api/v1/client-logs"
	clientLogMaxBodyBytes    = 8192
	clientLogMaxBatchSize    = 20
	clientLogMaxEventLen     = 48
	clientLogMaxMessageLen   = 300
	clientLogMaxDeviceLen    = 64
	clientLogMaxRouteLen     = 128
	clientLogLevelWarn       = "warn"
	clientLogLevelError      = "error"
	clientLogDefaultEvent    = "unknown"
	clientLogDefaultDevice   = "unknown"
	clientLogSourceValue     = "client"
	clientLogMessageText     = "Client console log"
	clientLogRateInterval    = 4 * time.Second
	clientLogRateBurst       = 15
	clientLogMaxTrackedUsers = 10000
	clientLogUserIdleTTL     = 5 * time.Minute
	clientLogRetryAfterSec   = "60"
	clientLogEmptyBatchErr   = "Entries must contain between 1 and 20 items"
	clientLogTooLargeErr     = "Request body too large"
	clientLogTooManyReqErr   = "Too Many Requests"
)

type clientLogEntry struct {
	Level     string `json:"level"`
	Event     string `json:"event"`
	Message   string `json:"message"`
	Device    string `json:"device"`
	Route     string `json:"route,omitempty"`
	Timestamp int64  `json:"timestamp,omitempty"`
}

type clientLogsRequest struct {
	Entries []clientLogEntry `json:"entries"`
}

type clientLogVisitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type clientLogUserLimiter struct {
	mu          sync.Mutex
	visitors    map[string]*clientLogVisitor
	interval    time.Duration
	burst       int
	maxVisitors int
	idleTTL     time.Duration
	nowFn       func() time.Time
}

func newClientLogUserLimiter(interval time.Duration, burst int) *clientLogUserLimiter {
	return &clientLogUserLimiter{
		visitors:    make(map[string]*clientLogVisitor),
		interval:    interval,
		burst:       burst,
		maxVisitors: clientLogMaxTrackedUsers,
		idleTTL:     clientLogUserIdleTTL,
		nowFn:       time.Now,
	}
}

func (l *clientLogUserLimiter) allow(userID string) bool {
	now := l.nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()

	v, exists := l.visitors[userID]
	if !exists {
		if len(l.visitors) >= l.maxVisitors {
			for k, existing := range l.visitors {
				if now.Sub(existing.lastSeen) > l.idleTTL {
					delete(l.visitors, k)
				}
			}
			for len(l.visitors) >= l.maxVisitors {
				var oldestKey string
				var oldestTime time.Time
				for k, existing := range l.visitors {
					if oldestKey == "" || existing.lastSeen.Before(oldestTime) {
						oldestKey = k
						oldestTime = existing.lastSeen
					}
				}
				if oldestKey == "" {
					break
				}
				delete(l.visitors, oldestKey)
			}
		}
		v = &clientLogVisitor{
			limiter:  rate.NewLimiter(rate.Every(l.interval), l.burst),
			lastSeen: now,
		}
		l.visitors[userID] = v
	} else {
		v.lastSeen = now
	}

	return v.limiter.AllowN(now, 1)
}

func sanitizeClientLogField(s string, maxRunes int) string {
	var b strings.Builder
	b.Grow(len(s))
	count := 0
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\t' {
			r = ' '
		} else if unicode.IsControl(r) || r == utf8.RuneError {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// HandleClientLogRoutes registers the authenticated frontend log ingestion endpoint.
func HandleClientLogRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	limiter := newClientLogUserLimiter(clientLogRateInterval, clientLogRateBurst)
	mux.Handle(clientLogsRoute, middleware(newClientLogsHandler(limiter)))
}

func newClientLogsHandler(limiter *clientLogUserLimiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		user := users.GetUser(ctx)
		if user == nil {
			http.Error(w, common.Unauthorized, http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, clientLogMaxBodyBytes)
		var req clientLogsRequest
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&req); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				http.Error(w, clientLogTooLargeErr, http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return
		}

		if len(req.Entries) == 0 || len(req.Entries) > clientLogMaxBatchSize {
			http.Error(w, clientLogEmptyBatchErr, http.StatusBadRequest)
			return
		}

		accepted := 0
		for _, entry := range req.Entries {
			if !limiter.allow(user.ID) {
				continue
			}
			accepted++

			msg := sanitizeClientLogField(entry.Message, clientLogMaxMessageLen)
			if msg == "" {
				continue
			}

			event := sanitizeClientLogField(entry.Event, clientLogMaxEventLen)
			if event == "" {
				event = clientLogDefaultEvent
			}

			device := sanitizeClientLogField(entry.Device, clientLogMaxDeviceLen)
			if device == "" {
				device = clientLogDefaultDevice
			}

			route := sanitizeClientLogField(entry.Route, clientLogMaxRouteLen)

			attrs := []any{
				"source", clientLogSourceValue,
				"user_id", user.ID,
				"event", event,
				"client_message", msg,
				"device", device,
			}
			if route != "" {
				attrs = append(attrs, "route", route)
			}
			if entry.Timestamp > 0 {
				attrs = append(attrs, "client_ts", entry.Timestamp)
			}

			if strings.EqualFold(strings.TrimSpace(entry.Level), clientLogLevelError) {
				slog.ErrorContext(ctx, clientLogMessageText, attrs...)
			} else {
				slog.WarnContext(ctx, clientLogMessageText, attrs...)
			}
		}

		if accepted == 0 {
			w.Header().Set("Retry-After", clientLogRetryAfterSec)
			http.Error(w, clientLogTooManyReqErr, http.StatusTooManyRequests)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})
}
