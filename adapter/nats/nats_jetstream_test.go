package nats_test

import (
	"testing"

	"github.com/bakhod1r/errorx"
	natsx "github.com/bakhod1r/errorx/adapter/nats"

	natsgo "github.com/nats-io/nats.go"
)

// Every JetStream API status maps to a code. The statuses are stable across
// server releases, so each branch is worth pinning down.
func TestHandleError_JetStreamAPIStatus(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		wantCode string
	}{
		{"not found", 404, errorx.ErrExtNatsNotFound},
		{"unavailable", 503, errorx.ErrExtNatsConnection},
		{"bad request", 400, errorx.ErrExtNatsMaxPayload},
		{"unauthorized", 401, errorx.ErrExtNatsAuth},
		{"forbidden", 403, errorx.ErrExtNatsAuth},
		{"timeout", 408, errorx.ErrExtNatsTimeout},
		{"unmapped status", 418, errorx.ErrExtNatsUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apiErr := &natsgo.APIError{
				Code:        tt.status,
				ErrorCode:   natsgo.ErrorCode(10059),
				Description: "jetstream said so",
			}

			err := natsx.HandleError(apiErr, "ORDERS", nil)
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := errorx.GetCode(err); got != tt.wantCode {
				t.Errorf("code = %q, want %q", got, tt.wantCode)
			}

			if err.Fields["js_status"] != tt.status {
				t.Errorf("js_status = %v, want %d", err.Fields["js_status"], tt.status)
			}
			if err.Fields["js_error_code"] != 10059 {
				t.Errorf("js_error_code = %v, want 10059", err.Fields["js_error_code"])
			}
		})
	}
}

// The server's own Description becomes the error details when the
// classification does not supply its own.
func TestHandleError_JetStreamDescriptionFallsThroughToDetails(t *testing.T) {
	apiErr := &natsgo.APIError{Code: 404, ErrorCode: natsgo.ErrorCode(10014), Description: "stream not found"}

	err := natsx.HandleError(apiErr, "ORDERS", nil)
	if err.Details != "stream not found" {
		t.Errorf("details = %q, want %q", err.Details, "stream not found")
	}
}
