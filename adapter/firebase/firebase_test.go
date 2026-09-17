package firebase

import (
	"errors"
	"github.com/bakhod1r/errorx"
	"testing"
)

func TestHandleFirebaseError(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		extraFields map[string]any
		wantNil     bool
		wantType    string
	}{
		{
			name:    "nil error returns nil",
			err:     nil,
			wantNil: true,
		},
		{
			name:     "registration-token-not-registered maps to invalid token",
			err:      errors.New("registration-token-not-registered"),
			wantType: errorx.ErrExtFirebaseInvalidToken,
		},
		{
			name:     "invalid-registration-token maps to invalid token",
			err:      errors.New("invalid-registration-token"),
			wantType: errorx.ErrExtFirebaseInvalidToken,
		},
		{
			name:     "quota-exceeded maps to quota exceeded",
			err:      errors.New("quota-exceeded"),
			wantType: errorx.ErrExtFirebaseQuotaExceeded,
		},
		{
			name:     "message-rate-exceeded maps to quota exceeded",
			err:      errors.New("message-rate-exceeded"),
			wantType: errorx.ErrExtFirebaseQuotaExceeded,
		},
		{
			name:     "unavailable maps to unavailable",
			err:      errors.New("unavailable"),
			wantType: errorx.ErrExtFirebaseUnavailable,
		},
		{
			name:     "internal-error maps to unavailable",
			err:      errors.New("internal-error"),
			wantType: errorx.ErrExtFirebaseUnavailable,
		},
		{
			name:     "timeout maps to unavailable",
			err:      errors.New("timeout"),
			wantType: errorx.ErrExtFirebaseUnavailable,
		},
		{
			name:     "deadline maps to unavailable",
			err:      errors.New("deadline"),
			wantType: errorx.ErrExtFirebaseUnavailable,
		},
		{
			name:     "unknown error maps to send failed",
			err:      errors.New("something unexpected"),
			wantType: errorx.ErrExtFirebaseSendFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := HandleError(tt.err, tt.extraFields)
			if tt.wantNil {
				if got != nil {
					t.Fatalf("expected nil, got %v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("expected non-nil AppError, got nil")
			}
			if got.Type != tt.wantType {
				t.Errorf("Type = %q, want %q", got.Type, tt.wantType)
			}
		})
	}
}

func TestHandleFirebaseError_ExtraFields(t *testing.T) {
	extra := map[string]any{
		"device_token": "abc123",
		"user_id":      42,
	}

	got := HandleError(errors.New("something"), extra)
	if got == nil {
		t.Fatal("expected non-nil AppError, got nil")
	}

	for k, want := range extra {
		v, ok := got.Fields[k]
		if !ok {
			t.Errorf("missing field %q", k)
			continue
		}
		if v != want {
			t.Errorf("Fields[%q] = %v, want %v", k, v, want)
		}
	}
}
