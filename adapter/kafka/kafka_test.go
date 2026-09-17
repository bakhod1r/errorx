package kafka_test

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	kafkax "github.com/bakhod1r/errorx/adapter/kafka"

	kafkago "github.com/segmentio/kafka-go"
)

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       kafkax.HandleError,
		ResourceKey:  "topic",
		UnknownErr:   errors.New("something kafka-go never returns"),
		FallbackCode: errorx.ErrExtKafkaUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "leader not available",
				Err:           kafkago.LeaderNotAvailable,
				WantCode:      errorx.ErrExtKafkaUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "request timed out",
				Err:           kafkago.RequestTimedOut,
				WantCode:      errorx.ErrExtKafkaTimeout,
				WantRetryable: true,
			},
			{
				Name:          "unknown topic",
				Err:           kafkago.UnknownTopicOrPartition,
				WantCode:      errorx.ErrExtKafkaTopicMissing,
				WantRetryable: false,
			},
			{
				Name:          "message too large",
				Err:           kafkago.MessageSizeTooLarge,
				WantCode:      errorx.ErrExtKafkaPayload,
				WantRetryable: false,
			},
			{
				Name:          "sasl auth failed",
				Err:           kafkago.SASLAuthenticationFailed,
				WantCode:      errorx.ErrExtKafkaAuth,
				WantRetryable: false,
			},
			{
				Name:          "rebalance in progress",
				Err:           kafkago.RebalanceInProgress,
				WantCode:      errorx.ErrExtKafkaRebalance,
				WantRetryable: true,
			},
			{
				Name:          "offset out of range",
				Err:           kafkago.OffsetOutOfRange,
				WantCode:      errorx.ErrExtKafkaOffset,
				WantRetryable: false,
			},
			{
				Name:          "group coordinator unavailable",
				Err:           kafkago.GroupCoordinatorNotAvailable,
				WantCode:      errorx.ErrExtKafkaUnavailable,
				WantRetryable: true,
			},
		},
	})
}

// The protocol code is what makes an incident searchable; losing it turns every
// Kafka error into the same log line.
func TestProtocolCodeRecorded(t *testing.T) {
	appErr := kafkax.HandleError(kafkago.LeaderNotAvailable, "orders", nil)

	if got := appErr.Fields["kafka_error_code"]; got != int(kafkago.LeaderNotAvailable) {
		t.Errorf("kafka_error_code = %v, want %d", got, int(kafkago.LeaderNotAvailable))
	}
	if got, _ := appErr.Fields["kafka_error_title"].(string); got == "" {
		t.Error("kafka_error_title was not recorded")
	}
	if appErr.Details == "" {
		t.Error("Details is empty; the broker's own description was dropped")
	}
}

// A topic that does not exist will not exist on the next attempt either.
// Retrying spends the entire backoff budget before surfacing a deployment bug.
func TestTopicMissingIsNotRetryable(t *testing.T) {
	if kafkax.IsRetryable(kafkago.UnknownTopicOrPartition) {
		t.Error("IsRetryable(UnknownTopicOrPartition) = true; a missing topic is a config fault")
	}
	if !kafkax.IsTopicMissing(kafkago.UnknownTopicOrPartition) {
		t.Error("IsTopicMissing = false")
	}
}

func TestRebalancePredicate(t *testing.T) {
	for _, err := range []error{kafkago.RebalanceInProgress, kafkago.ErrGenerationEnded} {
		if !kafkax.IsRebalance(err) {
			t.Errorf("IsRebalance(%v) = false", err)
		}
		if !kafkax.IsRetryable(err) {
			t.Errorf("IsRetryable(%v) = false; a rebalance clears on its own", err)
		}
	}
	if kafkax.IsRebalance(kafkago.MessageSizeTooLarge) {
		t.Error("IsRebalance(MessageSizeTooLarge) = true")
	}
	if kafkax.IsRebalance(nil) {
		t.Error("IsRebalance(nil) = true")
	}
}

// A cancelled context is the caller giving up, not the broker failing. Blaming
// Kafka would also mark it retryable, so the retry loop would fight the
// cancellation it was told to honor.
func TestContextCancellationIsNotABrokerFault(t *testing.T) {
	appErr := kafkax.HandleError(context.Canceled, "orders", nil)
	if appErr.Type != errorx.ErrExtKafkaTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrExtKafkaTimeout)
	}
	if got := appErr.Fields["error_type"]; got != "cancelled" {
		t.Errorf("error_type = %v, want \"cancelled\"", got)
	}
}

func TestDeadlineExceededIsTimeout(t *testing.T) {
	appErr := kafkax.HandleError(context.DeadlineExceeded, "orders", nil)
	if appErr.Type != errorx.ErrExtKafkaTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrExtKafkaTimeout)
	}
}

func TestNetworkErrorsClassified(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"dial refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, errorx.ErrExtKafkaConnection},
		{"eof", io.EOF, errorx.ErrExtKafkaConnection},
		{"unexpected eof", io.ErrUnexpectedEOF, errorx.ErrExtKafkaConnection},
		{"net timeout", &net.DNSError{IsTimeout: true}, errorx.ErrExtKafkaTimeout},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := kafkax.HandleError(c.err, "orders", nil).Type; got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

// A protocol code no version of this adapter has seen must not be assumed
// permanent: the driver's own Temporary verdict is better information than our
// silence, and assuming permanent strands failures that clear by themselves.
func TestUnlistedTemporaryCodeStaysRetryable(t *testing.T) {
	// NetworkException (13) is temporary and deliberately absent from the table.
	appErr := kafkax.HandleError(kafkago.NetworkException, "orders", nil)

	if !appErr.IsRetryable() {
		t.Errorf("code %q is not retryable, but the driver reports the error as temporary",
			appErr.Type)
	}
}

func TestGroupClosedIsConnectionError(t *testing.T) {
	if got := kafkax.HandleError(kafkago.ErrGroupClosed, "", nil).Type; got != errorx.ErrExtKafkaConnection {
		t.Errorf("code = %q, want %q", got, errorx.ErrExtKafkaConnection)
	}
}

// Classification must not sever the chain: callers still compare against the
// driver's own values.
func TestOriginalErrorRemainsComparable(t *testing.T) {
	appErr := kafkax.HandleError(kafkago.LeaderNotAvailable, "orders", nil)

	var kerr kafkago.Error
	if !errors.As(appErr, &kerr) {
		t.Fatal("errors.As lost the kafka.Error")
	}
	if kerr != kafkago.LeaderNotAvailable {
		t.Errorf("recovered %v, want LeaderNotAvailable", kerr)
	}
}

// A wrapped protocol error is the common case: kafka-go returns them nested
// inside its own write and read errors.
func TestWrappedProtocolErrorClassified(t *testing.T) {
	wrapped := errors.Join(errors.New("writing message"), kafkago.MessageSizeTooLarge)

	if got := kafkax.HandleError(wrapped, "orders", nil).Type; got != errorx.ErrExtKafkaPayload {
		t.Errorf("code = %q, want %q", got, errorx.ErrExtKafkaPayload)
	}
}
