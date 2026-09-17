// Package nats converts nats.go and JetStream failures into an errorx.AppError.
//
// Core NATS reports failures as sentinel values, so classification matches them
// with errors.Is. JetStream reports them as an *nats.APIError carrying an HTTP
// status and a server error code, and those are matched numerically. Neither
// path inspects error text.
//
//	import natsx "github.com/bakhod1r/errorx/adapter/nats"
//
//	if _, err := js.Publish(ctx, "orders.created", data); err != nil {
//		return natsx.HandleError(err, "orders.created", nil)
//	}
package nats

import (
	"context"
	"errors"
	"net"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"

	natsgo "github.com/nats-io/nats.go"
)

var spec = adapter.Spec{
	ResourceKey: "subject",
	Classify: []adapter.ClassifyFunc{
		classifyContext,
		classifyJetStream,
		classifyCore,
		classifyNetwork,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrExtNatsUnknown,
		Message: "nats operation failed",
	},
}

// HandleError converts a NATS error into an *errorx.AppError, or returns nil if
// err is nil. subject may be empty.
func HandleError(err error, subject string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, subject, extraFields)
}

func classifyContext(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsTimeout,
			Message: "nats operation deadline exceeded",
			Details: "The server did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsTimeout,
			Message: "nats operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
		}, true
	}
	return adapter.Classification{}, false
}

// classifyJetStream maps a server-side JetStream API error.
//
// It runs before the core sentinels because several JetStream errors satisfy
// errors.Is against a core sentinel as well, and the API error carries strictly
// more information.
func classifyJetStream(err error) (adapter.Classification, bool) {
	var apiErr *natsgo.APIError
	if !errors.As(err, &apiErr) || apiErr == nil {
		return adapter.Classification{}, false
	}

	c := apiStatusClassification(apiErr)
	if c.Fields == nil {
		c.Fields = map[string]any{}
	}
	c.Fields["js_error_code"] = int(apiErr.ErrorCode)
	c.Fields["js_status"] = apiErr.Code
	if c.Details == "" {
		c.Details = apiErr.Description
	}
	return c, true
}

// apiStatusClassification keys off the HTTP-shaped status JetStream returns.
//
// The per-error codes number in the hundreds and grow with every server
// release, while the status is a stable, deliberate summary of what the caller
// should do. Matching the status is the mapping that keeps working.
func apiStatusClassification(apiErr *natsgo.APIError) adapter.Classification {
	switch apiErr.Code {
	case 404:
		return adapter.Classification{
			Code:    errorx.ErrExtNatsNotFound,
			Message: "jetstream stream, consumer, or message does not exist",
			Fields:  map[string]any{"error_type": "not_found"},
		}
	case 503:
		return adapter.Classification{
			Code:    errorx.ErrExtNatsConnection,
			Message: "jetstream is unavailable",
			Fields:  map[string]any{"error_type": "unavailable"},
		}
	case 400:
		return adapter.Classification{
			Code:    errorx.ErrExtNatsMaxPayload,
			Message: "jetstream rejected the request",
			Fields:  map[string]any{"error_type": "bad_request"},
		}
	case 401, 403:
		return adapter.Classification{
			Code:    errorx.ErrExtNatsAuth,
			Message: "jetstream refused access",
			Fields:  map[string]any{"error_type": "auth"},
		}
	case 408:
		return adapter.Classification{
			Code:    errorx.ErrExtNatsTimeout,
			Message: "jetstream request timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}
	}

	return adapter.Classification{
		Code:    errorx.ErrExtNatsUnknown,
		Message: "jetstream returned an error",
		Fields:  map[string]any{"error_type": "jetstream"},
	}
}

// classifyCore maps the sentinels core NATS returns.
func classifyCore(err error) (adapter.Classification, bool) {
	switch {
	// Nothing is subscribed to the subject. Usually a service that has not
	// finished starting, which is precisely what a short retry is for.
	case errors.Is(err, natsgo.ErrNoResponders):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsNoResponders,
			Message: "no nats responders for the subject",
			Details: "No service is currently subscribed to this subject",
			Fields:  map[string]any{"error_type": "no_responders"},
		}, true

	case errors.Is(err, natsgo.ErrTimeout), errors.Is(err, natsgo.ErrDrainTimeout):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsTimeout,
			Message: "nats request timed out",
			Details: "The request timed out waiting for a reply",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true

	// The payload exceeds what the server accepts. Resending the same bytes
	// reproduces the same rejection.
	case errors.Is(err, natsgo.ErrMaxPayload), errors.Is(err, natsgo.ErrReconnectBufExceeded):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsMaxPayload,
			Message: "nats message exceeds the payload limit",
			Details: "The message is larger than the server accepts",
			Fields:  map[string]any{"error_type": "payload"},
		}, true

	case errors.Is(err, natsgo.ErrAuthorization),
		errors.Is(err, natsgo.ErrAuthExpired),
		errors.Is(err, natsgo.ErrAuthRevoked),
		errors.Is(err, natsgo.ErrAccountAuthExpired),
		errors.Is(err, natsgo.ErrPermissionViolation):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsAuth,
			Message: "nats authorization failed",
			Details: "The connection is not authorized for this operation",
			Fields:  map[string]any{"error_type": "auth"},
		}, true

	case errors.Is(err, natsgo.ErrConnectionClosed),
		errors.Is(err, natsgo.ErrConnectionDraining),
		errors.Is(err, natsgo.ErrConnectionReconnecting),
		errors.Is(err, natsgo.ErrNoServers),
		errors.Is(err, natsgo.ErrDisconnected),
		errors.Is(err, natsgo.ErrStaleConnection),
		errors.Is(err, natsgo.ErrInvalidConnection),
		errors.Is(err, natsgo.ErrMaxConnectionsExceeded),
		errors.Is(err, natsgo.ErrMaxAccountConnectionsExceeded):
		return adapter.Classification{
			Code:    errorx.ErrExtNatsConnection,
			Message: "nats connection is not usable",
			Details: "The connection to the server is closed or unavailable",
			Fields:  map[string]any{"error_type": "connection"},
		}, true
	}

	return adapter.Classification{}, false
}

func classifyNetwork(err error) (adapter.Classification, bool) {
	var netErr net.Error
	if !errors.As(err, &netErr) {
		return adapter.Classification{}, false
	}

	if netErr.Timeout() {
		return adapter.Classification{
			Code:    errorx.ErrExtNatsTimeout,
			Message: "nats network timeout",
			Details: "The connection to the server timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	}
	return adapter.Classification{
		Code:    errorx.ErrExtNatsConnection,
		Message: "nats network error",
		Details: "Could not reach the server",
		Fields:  map[string]any{"error_type": "connection"},
	}, true
}

// ============================================================================
// Predicates
// ============================================================================

// IsNoResponders reports whether nothing was subscribed to the subject. It is
// the failure a request/reply caller most often wants to retry rather than log.
func IsNoResponders(err error) bool { return hasCode(err, errorx.ErrExtNatsNoResponders) }

// IsNotFound reports whether a JetStream stream, consumer, or message is
// missing — a configuration fault, not a transient one.
func IsNotFound(err error) bool { return hasCode(err, errorx.ErrExtNatsNotFound) }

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
