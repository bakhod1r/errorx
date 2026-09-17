package nats_test

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	natsx "github.com/bakhod1r/errorx/adapter/nats"

	natsgo "github.com/nats-io/nats.go"
)

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       natsx.HandleError,
		ResourceKey:  "subject",
		UnknownErr:   errors.New("something nats.go never returns"),
		FallbackCode: errorx.ErrExtNatsUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "no responders",
				Err:           natsgo.ErrNoResponders,
				WantCode:      errorx.ErrExtNatsNoResponders,
				WantRetryable: true,
			},
			{
				Name:          "timeout",
				Err:           natsgo.ErrTimeout,
				WantCode:      errorx.ErrExtNatsTimeout,
				WantRetryable: true,
			},
			{
				Name:          "max payload",
				Err:           natsgo.ErrMaxPayload,
				WantCode:      errorx.ErrExtNatsMaxPayload,
				WantRetryable: false,
			},
			{
				Name:          "authorization violation",
				Err:           natsgo.ErrAuthorization,
				WantCode:      errorx.ErrExtNatsAuth,
				WantRetryable: false,
			},
			{
				Name:          "connection closed",
				Err:           natsgo.ErrConnectionClosed,
				WantCode:      errorx.ErrExtNatsConnection,
				WantRetryable: true,
			},
			{
				Name:          "no servers",
				Err:           natsgo.ErrNoServers,
				WantCode:      errorx.ErrExtNatsConnection,
				WantRetryable: true,
			},
			{
				Name:          "jetstream stream not found",
				Err:           natsgo.ErrStreamNotFound,
				WantCode:      errorx.ErrExtNatsNotFound,
				WantRetryable: false,
			},
			{
				Name:          "jetstream consumer not found",
				Err:           natsgo.ErrConsumerNotFound,
				WantCode:      errorx.ErrExtNatsNotFound,
				WantRetryable: false,
			},
			{
				Name:          "jetstream not enabled",
				Err:           natsgo.ErrJetStreamNotEnabled,
				WantCode:      errorx.ErrExtNatsConnection,
				WantRetryable: true,
			},
		},
	})
}

// Nothing subscribed usually means a service is still starting, so this is one
// of the few broker failures a short retry genuinely fixes.
func TestNoRespondersIsRetryable(t *testing.T) {
	if !natsx.IsNoResponders(natsgo.ErrNoResponders) {
		t.Error("IsNoResponders = false")
	}
	if !natsx.IsRetryable(natsgo.ErrNoResponders) {
		t.Error("IsRetryable(ErrNoResponders) = false; a subscriber may still be starting")
	}
	if natsx.IsNoResponders(nil) {
		t.Error("IsNoResponders(nil) = true")
	}
}

// A stream that does not exist will not exist on the retry. Treating it as
// transient spends the whole backoff budget hiding a configuration fault.
func TestStreamNotFoundIsNotRetryable(t *testing.T) {
	if natsx.IsRetryable(natsgo.ErrStreamNotFound) {
		t.Error("IsRetryable(ErrStreamNotFound) = true; a missing stream is a config fault")
	}
	if !natsx.IsNotFound(natsgo.ErrStreamNotFound) {
		t.Error("IsNotFound = false")
	}
}

func TestJetStreamAPIDetailsRecorded(t *testing.T) {
	appErr := natsx.HandleError(natsgo.ErrStreamNotFound, "orders", nil)

	if got := appErr.Fields["js_status"]; got != 404 {
		t.Errorf("js_status = %v, want 404", got)
	}
	if got, ok := appErr.Fields["js_error_code"].(int); !ok || got == 0 {
		t.Errorf("js_error_code = %v, want the server's error code", appErr.Fields["js_error_code"])
	}
	if appErr.Details == "" {
		t.Error("Details is empty; the server's description was dropped")
	}
}

// A JetStream error also satisfies errors.Is against core sentinels in some
// cases. The API error carries strictly more information, so it must win.
func TestJetStreamClassifiedBeforeCoreSentinels(t *testing.T) {
	if got := natsx.HandleError(natsgo.ErrStreamNotFound, "orders", nil).Type; got != errorx.ErrExtNatsNotFound {
		t.Errorf("code = %q, want %q", got, errorx.ErrExtNatsNotFound)
	}
}

func TestContextCancellationIsNotABrokerFault(t *testing.T) {
	appErr := natsx.HandleError(context.Canceled, "orders", nil)

	if appErr.Type != errorx.ErrExtNatsTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrExtNatsTimeout)
	}
	if got := appErr.Fields["error_type"]; got != "cancelled" {
		t.Errorf("error_type = %v, want \"cancelled\"", got)
	}
}

func TestNetworkErrorsClassified(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"dial refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, errorx.ErrExtNatsConnection},
		{"net timeout", &net.DNSError{IsTimeout: true}, errorx.ErrExtNatsTimeout},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := natsx.HandleError(c.err, "orders", nil).Type; got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

func TestOriginalErrorRemainsComparable(t *testing.T) {
	appErr := natsx.HandleError(natsgo.ErrNoResponders, "orders", nil)

	if !errors.Is(appErr, natsgo.ErrNoResponders) {
		t.Error("errors.Is lost the nats sentinel")
	}
}
