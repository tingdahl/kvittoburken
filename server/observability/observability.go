package observability

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
)

type contextKeyType string

const (
	traceContextKey   contextKeyType = "trace_id"
	sessionContextKey contextKeyType = "session_id"
	userIDContextKey  contextKeyType = "user_id"
	emailContextKey   contextKeyType = "email"
)

const (
	LogKeyTraceID   = "trace_id"
	LogKeySessionID = "session_id"
	LogKeyUserID    = "user_id"
	LogKeyEmail     = "email"
)

const (
	HeaderTraceID   = "Trace-ID"
	HeaderSessionID = "X-Session-ID"
	CookieSessionID = "session_id"
	HeaderGCPTrace  = "X-Cloud-Trace-Context"
)

// ContextHandler is a slog.Handler that pulls observability keys from context
type ContextHandler struct {
	Next slog.Handler
}

func (h *ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.Next.Enabled(ctx, level)
}

func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	if traceID, ok := ctx.Value(traceContextKey).(string); ok {
		r.AddAttrs(slog.String(LogKeyTraceID, traceID))
	}
	if sessionID, ok := ctx.Value(sessionContextKey).(string); ok {
		r.AddAttrs(slog.String(LogKeySessionID, sessionID))
	}
	if userID, ok := ctx.Value(userIDContextKey).(string); ok {
		r.AddAttrs(slog.String(LogKeyUserID, userID))
	}
	if email, ok := ctx.Value(emailContextKey).(string); ok {
		r.AddAttrs(slog.String(LogKeyEmail, email))
	}
	return h.Next.Handle(ctx, r)
}

func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ContextHandler{Next: h.Next.WithAttrs(attrs)}
}

func (h *ContextHandler) WithGroup(name string) slog.Handler {
	return &ContextHandler{Next: h.Next.WithGroup(name)}
}

// TraceMiddleware ensures every request has a Trace-ID and Session-ID, injecting them into the context.
func TraceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Handle Trace ID
		traceID := GetTraceIDFromRequest(r)
		if traceID == "" {
			traceID = uuid.New().String()
		}

		// Handle Session ID
		sessionID := GetSessionIDFromRequest(r)
		if sessionID == "" {
			sessionID = uuid.New().String()
			SetSessionCookie(w, sessionID)
		}

		ctx := r.Context()
		ctx = context.WithValue(ctx, traceContextKey, traceID)
		ctx = context.WithValue(ctx, sessionContextKey, sessionID)

		SetTraceIDInResponse(w, traceID)
		SetSessionIDInResponse(w, sessionID)
		
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// GetTraceIDFromRequest extracts Trace-ID from headers, falling back to GCP standard.
func GetTraceIDFromRequest(r *http.Request) string {
	id := r.Header.Get(HeaderTraceID)
	if id == "" {
		id = r.Header.Get(HeaderGCPTrace)
	}
	return id
}

// SetTraceIDInResponse sets the Trace-ID header in the response.
func SetTraceIDInResponse(w http.ResponseWriter, id string) {
	w.Header().Set(HeaderTraceID, id)
}

// GetSessionIDFromRequest extracts Session-ID from headers or cookies.
func GetSessionIDFromRequest(r *http.Request) string {
	id := r.Header.Get(HeaderSessionID)
	if id == "" {
		if cookie, err := r.Cookie(CookieSessionID); err == nil {
			id = cookie.Value
		}
	}
	return id
}

// SetSessionIDInResponse sets the Session-ID header in the response.
func SetSessionIDInResponse(w http.ResponseWriter, id string) {
	w.Header().Set(HeaderSessionID, id)
}

// SetSessionCookie sets the persistent session cookie.
func SetSessionCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieSessionID,
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400 * 30, // 30 days
	})
}

// GetTraceID returns the trace ID from the context if present.
func GetTraceID(ctx context.Context) string {
	val, _ := ctx.Value(traceContextKey).(string)
	return val
}

// GetSessionID returns the session ID from the context if present.
func GetSessionID(ctx context.Context) string {
	val, _ := ctx.Value(sessionContextKey).(string)
	return val
}

// WithUserContext injects user identity into the context for automatic logging.
func WithUserContext(ctx context.Context, userID, email string) context.Context {
	ctx = context.WithValue(ctx, userIDContextKey, userID)
	ctx = context.WithValue(ctx, emailContextKey, email)
	return ctx
}
