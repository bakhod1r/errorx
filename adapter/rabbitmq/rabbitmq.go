// Package rabbitmq converts amqp091-go failures into an errorx.AppError.
//
// Classification is driven by the AMQP 0-9-1 reply code carried on
// *amqp091.Error, not by error text. The codes are fixed by the protocol
// specification, so they stay meaningful across driver releases.
//
//	import rabbitx "github.com/bakhod1r/errorx/adapter/rabbitmq"
//
//	if err := ch.PublishWithContext(ctx, exchange, key, false, false, msg); err != nil {
//		return rabbitx.HandleError(err, exchange, map[string]any{"routing_key": key})
//	}
package rabbitmq

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"

	amqp "github.com/rabbitmq/amqp091-go"
)

// AMQP 0-9-1 reply codes. The driver keeps its copies unexported, so they are
// restated here rather than matched by name through reflection.
const (
	codeContentTooLarge    = 311
	codeNoRoute            = 312
	codeNoConsumers        = 313
	codeConnectionForced   = 320
	codeInvalidPath        = 402
	codeAccessRefused      = 403
	codeNotFound           = 404
	codeResourceLocked     = 405
	codePreconditionFailed = 406
	codeFrameError         = 501
	codeSyntaxError        = 502
	codeCommandInvalid     = 503
	codeChannelError       = 504
	codeUnexpectedFrame    = 505
	codeResourceError      = 506
	codeNotAllowed         = 530
	codeNotImplemented     = 540
	codeInternalError      = 541
)

var spec = adapter.Spec{
	ResourceKey: "exchange",
	Classify: []adapter.ClassifyFunc{
		classifyContext,
		classifyAMQP,
		classifyNetwork,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrExtRabbitUnknown,
		Message: "rabbitmq operation failed",
	},
}

// HandleError converts an amqp091-go error into an *errorx.AppError, or returns
// nil if err is nil. resource names the exchange or queue involved and may be
// empty.
func HandleError(err error, resource string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, resource, extraFields)
}

// NackError reports a publish that the broker declined to confirm.
//
// A nack arrives as a false confirmation rather than as an error value, so
// there is nothing for HandleError to classify — the caller has to say so.
func NackError(exchange, routingKey string) *errorx.AppError {
	appErr := errorx.AutoSourceSkip(
		errorx.New(errorx.ErrExtRabbitNack, "rabbitmq did not confirm the publish"), 1)
	_ = appErr.WithDetails("The broker declined to confirm the message")
	if exchange != "" {
		_ = appErr.WithField("exchange", exchange)
	}
	if routingKey != "" {
		_ = appErr.WithField("routing_key", routingKey)
	}
	return appErr
}

// classifyContext catches cancellation first: a caller that gave up is not a
// broker fault, and calling it one would also make it retryable.
func classifyContext(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitTimeout,
			Message: "rabbitmq operation deadline exceeded",
			Details: "The broker did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitTimeout,
			Message: "rabbitmq operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
		}, true
	}
	return adapter.Classification{}, false
}

// classifyAMQP maps the broker's reply code.
func classifyAMQP(err error) (adapter.Classification, bool) {
	var aerr *amqp.Error
	if !errors.As(err, &aerr) || aerr == nil {
		return adapter.Classification{}, false
	}

	c := replyCodeClassification(aerr)
	if c.Fields == nil {
		c.Fields = map[string]any{}
	}
	c.Fields["amqp_code"] = aerr.Code
	c.Fields["amqp_server_initiated"] = aerr.Server
	// The reason interpolates queue and exchange names ("NOT_FOUND - no queue
	// 'orders'"), so it stays in Fields rather than in the client-facing
	// Details. Kafka and NATS descriptions are fixed protocol text and do not
	// need this treatment.
	c.Fields[adapter.DriverErrorField] = aerr.Reason
	return c, true
}

//nolint:funlen // a protocol code table; splitting it hides the mapping
func replyCodeClassification(aerr *amqp.Error) adapter.Classification {
	switch aerr.Code {
	// The broker went away or is shutting down. It comes back.
	case codeConnectionForced, codeChannelError:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitUnavailable,
			Message: "rabbitmq closed the connection",
			Details: "The message broker closed the connection",
			Fields:  map[string]any{"error_type": "unavailable"},
		}

	// Broker-side resource exhaustion: memory or disk alarm, usually.
	case codeResourceError, codeInternalError:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitUnavailable,
			Message: "rabbitmq reported a resource or internal error",
			Details: "The message broker is out of resources",
			Fields:  map[string]any{"error_type": "unavailable"},
		}

	case codeAccessRefused, codeNotAllowed, codeInvalidPath:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitAuth,
			Message: "rabbitmq refused access",
			Details: "The message broker refused access",
			Fields:  map[string]any{"error_type": "auth"},
		}

	case codeNotFound:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitNotFound,
			Message: "rabbitmq queue or exchange does not exist",
			Details: "The target queue or exchange does not exist",
			Fields:  map[string]any{"error_type": "not_found"},
		}

	// The message reached the broker and went nowhere. The binding is wrong,
	// so the next attempt lands in the same void.
	case codeNoRoute, codeNoConsumers:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitNoRoute,
			Message: "rabbitmq could not route the message",
			Details: "The message did not match any binding",
			Fields:  map[string]any{"error_type": "no_route"},
		}

	// A declaration disagreed with what already exists, or a queue is held
	// exclusively elsewhere. Both need a change, not a wait.
	case codePreconditionFailed, codeResourceLocked:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitPrecondition,
			Message: "rabbitmq rejected the request configuration",
			Details: "The request conflicts with the existing broker configuration",
			Fields:  map[string]any{"error_type": "precondition"},
		}

	// We spoke the protocol wrong, or sent something oversized. Our bug.
	case codeFrameError, codeSyntaxError, codeCommandInvalid,
		codeUnexpectedFrame, codeNotImplemented, codeContentTooLarge:
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitPrecondition,
			Message: "rabbitmq rejected the request",
			Details: "The message broker rejected the request",
			Fields:  map[string]any{"error_type": "protocol"},
		}
	}

	return unlistedReplyCodeClassification(aerr)
}

// unlistedReplyCodeClassification handles reply codes the table does not name.
//
// The driver sets Recover on every error it constructs, and that flag is the
// specification's own statement about whether retrying can help. Deferring to
// it beats assuming permanence for a code we simply have not enumerated.
func unlistedReplyCodeClassification(aerr *amqp.Error) adapter.Classification {
	if aerr.Recover {
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitUnavailable,
			Message: "rabbitmq reported a recoverable error",
			Details: "The message broker reported a temporary failure",
			Fields:  map[string]any{"error_type": "recoverable"},
		}
	}
	return adapter.Classification{
		Code:    errorx.ErrExtRabbitUnknown,
		Message: "rabbitmq returned an error",
		Details: "The message broker returned an error",
		Fields:  map[string]any{"error_type": "protocol"},
	}
}

// classifyNetwork covers failures below the protocol, where the broker never
// got to reply with a code.
func classifyNetwork(err error) (adapter.Classification, bool) {
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return adapter.Classification{
				Code:    errorx.ErrExtRabbitTimeout,
				Message: "rabbitmq network timeout",
				Details: "The connection to the broker timed out",
				Fields:  map[string]any{"error_type": "timeout"},
			}, true
		}
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitConnection,
			Message: "rabbitmq network error",
			Details: "Could not reach the broker",
			Fields:  map[string]any{"error_type": "connection"},
		}, true
	}

	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, amqp.ErrDeliveryNotInitialized) {
		return adapter.Classification{
			Code:    errorx.ErrExtRabbitConnection,
			Message: "rabbitmq connection closed",
			Details: "The connection to the broker was closed",
			Fields:  map[string]any{"error_type": "connection"},
		}, true
	}

	return adapter.Classification{}, false
}

// ============================================================================
// Predicates
// ============================================================================

// IsNoRoute reports whether the message was accepted but routed nowhere. It is
// the failure most often mistaken for success, because publishing returned no
// error at the time.
func IsNoRoute(err error) bool { return hasCode(err, errorx.ErrExtRabbitNoRoute) }

// IsPrecondition reports whether the broker rejected the request's shape —
// mismatched queue arguments, an exclusive queue, a protocol violation.
func IsPrecondition(err error) bool { return hasCode(err, errorx.ErrExtRabbitPrecondition) }

// IsRetryable reports whether err is worth retrying, according to the registry
// policy of the code it classifies into.
func IsRetryable(err error) bool {
	appErr := HandleError(err, "", nil)
	return appErr != nil && appErr.IsRetryable()
}

// hasCode classifies err and compares, without handing a typed-nil *AppError
// to the errorx helpers when err is nil.
func hasCode(err error, code string) bool {
	appErr := HandleError(err, "", nil)
	return appErr != nil && appErr.Type == code
}
