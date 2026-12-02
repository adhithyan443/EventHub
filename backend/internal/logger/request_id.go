package logger

import (
	"context"
	"log/slog"
)

type requestIDContextKey struct{}

// WithRequestID returns a derived context carrying the given request ID for structured logging.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if requestID == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

// RequestIDFromContext extracts the request ID previously stored in ctx, if any.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if reqID, ok := ctx.Value(requestIDContextKey{}).(string); ok && reqID != "" {
		return reqID
	}
	if reqID, ok := ctx.Value("request_id").(string); ok && reqID != "" {
		return reqID
	}
	return ""
}

// RequestIDAttr returns a slog attribute for request_id when present on ctx, or an empty Attr otherwise.
func RequestIDAttr(ctx context.Context) slog.Attr {
	reqID := RequestIDFromContext(ctx)
	if reqID == "" {
		return slog.Attr{}
	}
	return slog.String("request_id", reqID)
}

type requestIDHandler struct {
	next slog.Handler
}

// WithContextRequestID wraps a *slog.Logger so every *Context log automatically includes request_id
// from ctx when present and not already attached explicitly on the record.
func WithContextRequestID(l *slog.Logger) *slog.Logger {
	if l == nil {
		l = slog.Default()
	}
	h := l.Handler()
	if _, ok := h.(*requestIDHandler); ok {
		return l
	}
	return slog.New(&requestIDHandler{next: h})
}

func (h *requestIDHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *requestIDHandler) Handle(ctx context.Context, rec slog.Record) error {
	if reqID := RequestIDFromContext(ctx); reqID != "" && !recordHasRequestID(rec) {
		cloned := rec.Clone()
		cloned.AddAttrs(slog.String("request_id", reqID))
		return h.next.Handle(ctx, cloned)
	}
	return h.next.Handle(ctx, rec)
}

func (h *requestIDHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &requestIDHandler{next: h.next.WithAttrs(attrs)}
}

func (h *requestIDHandler) WithGroup(name string) slog.Handler {
	return &requestIDHandler{next: h.next.WithGroup(name)}
}

func recordHasRequestID(rec slog.Record) bool {
	found := false
	rec.Attrs(func(a slog.Attr) bool {
		if a.Key == "request_id" {
			found = true
			return false
		}
		return true
	})
	return found
}
