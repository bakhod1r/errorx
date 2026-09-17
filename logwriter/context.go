package logwriter

import (
	"context"

	"github.com/bakhod1r/errorx"

	"github.com/google/uuid"
)

// Legacy context keys. A plain string is a collision risk — any package can
// write the same key — so errorx defines typed keys instead, and these exist
// only so middleware written against the old behavior keeps working.
const (
	legacyRequestIDKey = "request_id"
	legacyUserIDKey    = "user_id"
)

// requestIDFrom returns the request ID a context carries.
//
// It reads errorx.ContextKeyRequestID first and the plain string key second.
// The two are different keys — a typed ContextKey never matches an untyped
// string — so a caller that set the request ID the way the root package
// documents used to get nothing here at all.
func requestIDFrom(ctx context.Context) *uuid.UUID {
	if id := parseUUID(ctx.Value(errorx.ContextKeyRequestID)); id != nil {
		return id
	}
	return parseUUID(ctx.Value(legacyRequestIDKey)) //nolint:staticcheck // legacy key, read-only
}

// userIDFrom returns the user ID a context carries, on the same terms.
func userIDFrom(ctx context.Context) *uuid.UUID {
	if id := parseUUID(ctx.Value(errorx.ContextKeyUserID)); id != nil {
		return id
	}
	return parseUUID(ctx.Value(legacyUserIDKey)) //nolint:staticcheck // legacy key, read-only
}

// parseUUID accepts either a uuid.UUID or a string holding one. Anything else,
// including a string that is not a UUID, yields nil: an identifier that cannot
// be stored is better absent than guessed at.
func parseUUID(value any) *uuid.UUID {
	switch typed := value.(type) {
	case uuid.UUID:
		return &typed
	case string:
		if id, err := uuid.Parse(typed); err == nil {
			return &id
		}
	}
	return nil
}
