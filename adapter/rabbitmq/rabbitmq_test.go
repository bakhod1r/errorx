package rabbitmq_test

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	rabbitx "github.com/bakhod1r/errorx/adapter/rabbitmq"

	amqp "github.com/rabbitmq/amqp091-go"
)

func amqpErr(code int, reason string, recoverable bool) *amqp.Error {
	return &amqp.Error{Code: code, Reason: reason, Server: true, Recover: recoverable}
}

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       rabbitx.HandleError,
		ResourceKey:  "exchange",
		UnknownErr:   errors.New("something amqp091 never returns"),
		FallbackCode: errorx.ErrExtRabbitUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "connection forced",
				Err:           amqpErr(320, "CONNECTION_FORCED - broker forced connection closure", true),
				WantCode:      errorx.ErrExtRabbitUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "internal error",
				Err:           amqpErr(541, "INTERNAL_ERROR", true),
				WantCode:      errorx.ErrExtRabbitUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "access refused",
				Err:           amqpErr(403, "ACCESS_REFUSED - login was refused", false),
				WantCode:      errorx.ErrExtRabbitAuth,
				WantRetryable: false,
			},
			{
				Name:          "not found",
				Err:           amqpErr(404, "NOT_FOUND - no queue 'orders'", false),
				WantCode:      errorx.ErrExtRabbitNotFound,
				WantRetryable: false,
			},
			{
				Name:          "no route",
				Err:           amqpErr(312, "NO_ROUTE", false),
				WantCode:      errorx.ErrExtRabbitNoRoute,
				WantRetryable: false,
			},
			{
				Name:          "precondition failed",
				Err:           amqpErr(406, "PRECONDITION_FAILED - inequivalent arg 'durable'", false),
				WantCode:      errorx.ErrExtRabbitPrecondition,
				WantRetryable: false,
			},
			{
				Name:          "resource locked",
				Err:           amqpErr(405, "RESOURCE_LOCKED", false),
				WantCode:      errorx.ErrExtRabbitPrecondition,
				WantRetryable: false,
			},
			{
				Name:          "resource error",
				Err:           amqpErr(506, "RESOURCE_ERROR", true),
				WantCode:      errorx.ErrExtRabbitUnavailable,
				WantRetryable: true,
			},
		},
	})
}

func TestReplyCodeRecorded(t *testing.T) {
	appErr := rabbitx.HandleError(amqpErr(404, "NOT_FOUND - no queue 'orders'", false), "events", nil)

	if got := appErr.Fields["amqp_code"]; got != 404 {
		t.Errorf("amqp_code = %v, want 404", got)
	}
	if got := appErr.Fields["amqp_server_initiated"]; got != true {
		t.Errorf("amqp_server_initiated = %v, want true", got)
	}
	// The reason names the queue, so it stays internal.
	if got := appErr.Fields["driver_error"]; got != "NOT_FOUND - no queue 'orders'" {
		t.Errorf("driver_error = %v, want the broker's reason", got)
	}
	if strings.Contains(appErr.Details, "orders") {
		t.Errorf("Details = %q leaks the queue name to clients", appErr.Details)
	}
}

// A message that routed nowhere routes nowhere on the retry too: the binding is
// wrong, not the moment. Retrying hides a misconfiguration behind a backoff.
func TestNoRouteIsNotRetryable(t *testing.T) {
	err := amqpErr(312, "NO_ROUTE", false)

	if rabbitx.IsRetryable(err) {
		t.Error("IsRetryable(NO_ROUTE) = true; the binding is wrong, not the timing")
	}
	if !rabbitx.IsNoRoute(err) {
		t.Error("IsNoRoute = false")
	}
	if rabbitx.IsNoRoute(nil) {
		t.Error("IsNoRoute(nil) = true")
	}
}

func TestPreconditionPredicate(t *testing.T) {
	if !rabbitx.IsPrecondition(amqpErr(406, "PRECONDITION_FAILED", false)) {
		t.Error("IsPrecondition(406) = false")
	}
	if rabbitx.IsPrecondition(amqpErr(404, "NOT_FOUND", false)) {
		t.Error("IsPrecondition(404) = true")
	}
}

// A code the table does not name must defer to the protocol's own Recover flag
// rather than being assumed permanent.
func TestUnlistedRecoverableCodeStaysRetryable(t *testing.T) {
	appErr := rabbitx.HandleError(amqpErr(999, "something new", true), "events", nil)

	if !appErr.IsRetryable() {
		t.Errorf("code %q is not retryable, but the broker set Recover", appErr.Type)
	}
}

func TestUnlistedUnrecoverableCodeIsFatal(t *testing.T) {
	appErr := rabbitx.HandleError(amqpErr(999, "something new", false), "events", nil)

	if appErr.Type != errorx.ErrExtRabbitUnknown {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrExtRabbitUnknown)
	}
	if appErr.IsRetryable() {
		t.Error("IsRetryable = true although the broker did not set Recover")
	}
}

func TestErrClosedIsUnavailable(t *testing.T) {
	// amqp.ErrClosed is itself an *amqp.Error with the ChannelError code.
	got := rabbitx.HandleError(amqp.ErrClosed, "events", nil).Type
	if got != errorx.ErrExtRabbitUnavailable {
		t.Errorf("code = %q, want %q", got, errorx.ErrExtRabbitUnavailable)
	}
}

func TestNetworkErrorsClassified(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"dial refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, errorx.ErrExtRabbitConnection},
		{"eof", io.EOF, errorx.ErrExtRabbitConnection},
		{"net timeout", &net.DNSError{IsTimeout: true}, errorx.ErrExtRabbitTimeout},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rabbitx.HandleError(c.err, "events", nil).Type; got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

func TestContextCancellationIsNotABrokerFault(t *testing.T) {
	appErr := rabbitx.HandleError(context.Canceled, "events", nil)

	if appErr.Type != errorx.ErrExtRabbitTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrExtRabbitTimeout)
	}
	if got := appErr.Fields["error_type"]; got != "cancelled" {
		t.Errorf("error_type = %v, want \"cancelled\"", got)
	}
}

// A nack is a false confirmation, not an error value, so it has no driver error
// to classify — but it still has to reach the caller as a real failure.
func TestNackError(t *testing.T) {
	appErr := rabbitx.NackError("events", "order.created")

	if appErr.Type != errorx.ErrExtRabbitNack {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrExtRabbitNack)
	}
	if !appErr.IsRetryable() {
		t.Error("IsRetryable = false; an unconfirmed publish is worth resending")
	}
	if got := appErr.Fields["routing_key"]; got != "order.created" {
		t.Errorf("routing_key = %v, want \"order.created\"", got)
	}
	if got, _ := appErr.Fields["function"].(string); got == "" || got == "unknown" {
		t.Error("no source recorded")
	}
}

func TestOriginalErrorRemainsComparable(t *testing.T) {
	orig := amqpErr(404, "NOT_FOUND", false)
	appErr := rabbitx.HandleError(orig, "events", nil)

	var aerr *amqp.Error
	if !errors.As(appErr, &aerr) {
		t.Fatal("errors.As lost the *amqp.Error")
	}
	if aerr.Code != 404 {
		t.Errorf("recovered code %d, want 404", aerr.Code)
	}
}
