package logwriter

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/bakhod1r/errorx"

	"github.com/google/uuid"
)

// A typed ContextKey and a plain string are different keys, so a caller that
// set the request ID the way the root package documents used to reach nothing
// here.
func TestContextIDsReadBothTheTypedAndLegacyKeys(t *testing.T) {
	id := uuid.New()

	tests := []struct {
		name string
		ctx  func() context.Context
	}{
		{
			name: "errorx typed key, string value",
			ctx: func() context.Context {
				return context.WithValue(context.Background(), errorx.ContextKeyRequestID, id.String())
			},
		},
		{
			name: "errorx typed key, uuid value",
			ctx: func() context.Context {
				return context.WithValue(context.Background(), errorx.ContextKeyRequestID, id)
			},
		},
		{
			name: "legacy string key",
			ctx: func() context.Context {
				return context.WithValue(context.Background(), legacyRequestIDKey, id) //nolint:staticcheck // the legacy shape under test
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := requestIDFrom(test.ctx())
			if got == nil {
				t.Fatal("request ID not found")
			}
			if *got != id {
				t.Fatalf("request ID = %v, want %v", got, id)
			}
		})
	}
}

func TestUserIDFromTypedKey(t *testing.T) {
	id := uuid.New()
	ctx := context.WithValue(context.Background(), errorx.ContextKeyUserID, id.String())

	got := userIDFrom(ctx)
	if got == nil || *got != id {
		t.Fatalf("user ID = %v, want %v", got, id)
	}
}

func TestContextIDsIgnoreWhatCannotBeAnIdentifier(t *testing.T) {
	ctx := context.WithValue(context.Background(), errorx.ContextKeyRequestID, "not-a-uuid")
	if got := requestIDFrom(ctx); got != nil {
		t.Fatalf("request ID = %v, want nil for a value that is not a UUID", got)
	}

	ctx = context.WithValue(context.Background(), errorx.ContextKeyUserID, 42)
	if got := userIDFrom(ctx); got != nil {
		t.Fatalf("user ID = %v, want nil for a value of the wrong type", got)
	}

	if got := requestIDFrom(context.Background()); got != nil {
		t.Fatalf("request ID = %v, want nil when the context carries none", got)
	}
}

func TestExtractHTTPContextUsesTheTypedKey(t *testing.T) {
	id := uuid.New()
	request := httptest.NewRequest("GET", "/v1/users/7", nil)
	request = request.WithContext(context.WithValue(request.Context(), errorx.ContextKeyRequestID, id))

	httpCtx := ExtractHTTPContext(request)
	if httpCtx.RequestID == nil || *httpCtx.RequestID != id {
		t.Fatalf("RequestID = %v, want %v", httpCtx.RequestID, id)
	}
	if httpCtx.Path != "/v1/users/7" || httpCtx.Method != "GET" {
		t.Fatalf("path/method = %q %q", httpCtx.Path, httpCtx.Method)
	}
}
