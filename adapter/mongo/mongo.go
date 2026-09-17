// Package mongo converts mongo-driver failures into an errorx.AppError.
//
// Classification uses the server's numeric error codes and its error labels,
// never error text. MongoDB assigns codes centrally and they do not change
// meaning between releases; messages do.
//
// Mongo is a store the application owns, so its failures classify into the
// REPO_* codes rather than EXT_* ones. A repository built on this adapter maps
// upward through errorx.MapRepoToServiceError like any other.
//
//	import mongox "github.com/bakhod1r/errorx/adapter/mongo"
//
//	if err := coll.FindOne(ctx, filter).Decode(&u); err != nil {
//		return mongox.HandleError(err, "users", map[string]any{"user_id": id})
//	}
package mongo

import (
	"context"
	"errors"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"

	mongodriver "go.mongodb.org/mongo-driver/v2/mongo"
)

// MongoDB server error codes. Restated here because the driver does not export
// them as named constants.
//
// Reference: https://github.com/mongodb/mongo/blob/master/src/mongo/base/error_codes.yml
const (
	codeHostUnreachable          = 6
	codeHostNotFound             = 7
	codeUnauthorized             = 13
	codeAuthenticationFailed     = 18
	codeMaxTimeMSExpired         = 50
	codeShutdownInProgress       = 91
	codeNetworkTimeout           = 89
	codeWriteConflict            = 112
	codeDocumentValidationFailed = 121
	codePrimarySteppedDown       = 189
	codeExceededTimeLimit        = 262
	codeNotWritablePrimary       = 10107
	codeDuplicateKey             = 11000
	codeDuplicateKeyLegacy       = 11001
	codeInterruptedAtShutdown    = 11600
	codeInterruptedDueToReplSet  = 11602
	codeSocketException          = 9001
	codeNotPrimaryNoSecondaryOK  = 13435
	codeNotPrimaryOrSecondary    = 13436
	codeOutOfDiskSpace           = 14031
	codeDuplicateKeyIndexBuild   = 12582
)

// Error labels the server attaches to say an operation is safe to redo.
const (
	labelTransientTransaction = "TransientTransactionError"
	labelUnknownCommitResult  = "UnknownTransactionCommitResult"
	labelRetryableWrite       = "RetryableWriteError"
)

var spec = adapter.Spec{
	ResourceKey: "collection",
	Classify: []adapter.ClassifyFunc{
		classifySentinel,
		classifyContext,
		classifyLabels,
		classifyServerCode,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrRepoUnknown,
		Message: "mongo operation failed",
	},
}

// HandleError converts a mongo-driver error into an *errorx.AppError, or
// returns nil if err is nil. collection may be empty.
func HandleError(err error, collection string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, collection, extraFields)
}

// classifySentinel handles the driver's own values, which carry no server code.
func classifySentinel(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, mongodriver.ErrNoDocuments):
		return adapter.Classification{
			Code:    errorx.ErrRepoNotFound,
			Message: "mongo query matched no documents",
			Details: "The requested document does not exist",
			Fields:  map[string]any{"error_type": "not_found"},
		}, true

	case errors.Is(err, mongodriver.ErrClientDisconnected):
		return adapter.Classification{
			Code:    errorx.ErrRepoConnection,
			Message: "mongo client is disconnected",
			Details: "The database client has been disconnected",
			Fields:  map[string]any{"error_type": "connection"},
		}, true

	// Server selection failing means the driver could not find a usable node:
	// an election, a partition, or everything genuinely down. All resolve on
	// their own or not at all, and the caller cannot tell which — so retry.
	case mongodriver.IsTimeout(err) && mongodriver.IsNetworkError(err):
		return adapter.Classification{
			Code:    errorx.ErrRepoUnavailable,
			Message: "mongo server selection timed out",
			Details: "No database node was available to serve the request",
			Fields:  map[string]any{"error_type": "unavailable"},
		}, true
	}
	return adapter.Classification{}, false
}

func classifyContext(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "mongo operation deadline exceeded",
			Details: "The database did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "mongo operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
		}, true
	}
	return adapter.Classification{}, false
}

// classifyLabels runs before the numeric codes because a label is the server's
// direct statement that the operation can be redone, and it applies across
// several unrelated codes. Reading the code first would classify a retryable
// transaction abort as whatever incidental failure aborted it.
func classifyLabels(err error) (adapter.Classification, bool) {
	var serverErr mongodriver.ServerError
	if !errors.As(err, &serverErr) {
		return adapter.Classification{}, false
	}

	for _, label := range []string{
		labelTransientTransaction,
		labelUnknownCommitResult,
		labelRetryableWrite,
	} {
		if serverErr.HasErrorLabel(label) {
			return adapter.Classification{
				Code:    errorx.ErrRepoSerialization,
				Message: "mongo reported a retryable transaction failure",
				Details: "The operation conflicted and can be retried",
				Fields: map[string]any{
					"error_type":  "serialization",
					"mongo_label": label,
					"mongo_codes": serverErr.ErrorCodes(),
				},
			}, true
		}
	}
	return adapter.Classification{}, false
}

// classifyServerCode maps the server's numeric error codes.
func classifyServerCode(err error) (adapter.Classification, bool) {
	var serverErr mongodriver.ServerError
	if !errors.As(err, &serverErr) {
		return adapter.Classification{}, false
	}

	codes := serverErr.ErrorCodes()
	c := serverCodeClassification(serverErr)
	if c.Fields == nil {
		c.Fields = map[string]any{}
	}
	c.Fields["mongo_codes"] = codes
	return c, true
}

//nolint:funlen // a server error-code table; splitting it hides the mapping
func serverCodeClassification(serverErr mongodriver.ServerError) adapter.Classification {
	switch {
	case serverErr.HasErrorCode(codeDuplicateKey),
		serverErr.HasErrorCode(codeDuplicateKeyLegacy),
		serverErr.HasErrorCode(codeDuplicateKeyIndexBuild):
		return adapter.Classification{
			Code:    errorx.ErrRepoAlreadyExists,
			Message: "mongo duplicate key",
			Details: "A document with the same unique key already exists",
			Fields:  map[string]any{"error_type": "duplicate"},
		}

	case serverErr.HasErrorCode(codeDocumentValidationFailed):
		return adapter.Classification{
			Code:    errorx.ErrRepoConstraint,
			Message: "mongo document validation failed",
			Details: "The document does not satisfy the collection's validation rules",
			Fields:  map[string]any{"error_type": "constraint"},
		}

	// A write conflict is two writers touching the same document. Nothing is
	// wrong with either one; redoing it usually succeeds.
	case serverErr.HasErrorCode(codeWriteConflict):
		return adapter.Classification{
			Code:    errorx.ErrRepoSerialization,
			Message: "mongo write conflict",
			Details: "The document was modified concurrently; the write can be retried",
			Fields:  map[string]any{"error_type": "serialization"},
		}

	// The node is stepping down, shutting down, or is no longer primary.
	// Another node takes over without anyone intervening.
	case serverErr.HasErrorCode(codeShutdownInProgress),
		serverErr.HasErrorCode(codeInterruptedAtShutdown),
		serverErr.HasErrorCode(codeInterruptedDueToReplSet),
		serverErr.HasErrorCode(codePrimarySteppedDown),
		serverErr.HasErrorCode(codeNotWritablePrimary),
		serverErr.HasErrorCode(codeNotPrimaryNoSecondaryOK),
		serverErr.HasErrorCode(codeNotPrimaryOrSecondary),
		serverErr.HasErrorCode(codeHostUnreachable),
		serverErr.HasErrorCode(codeHostNotFound),
		serverErr.HasErrorCode(codeSocketException):
		return adapter.Classification{
			Code:    errorx.ErrRepoUnavailable,
			Message: "mongo node is not available",
			Details: "The database node cannot serve the request right now",
			Fields:  map[string]any{"error_type": "unavailable"},
		}

	case serverErr.HasErrorCode(codeMaxTimeMSExpired),
		serverErr.HasErrorCode(codeExceededTimeLimit),
		serverErr.HasErrorCode(codeNetworkTimeout):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "mongo operation exceeded its time limit",
			Details: "The database operation took too long",
			Fields:  map[string]any{"error_type": "timeout"},
		}

	case serverErr.HasErrorCode(codeUnauthorized),
		serverErr.HasErrorCode(codeAuthenticationFailed):
		return adapter.Classification{
			Code:    errorx.ErrRepoUnauthorized,
			Message: "mongo authentication or authorization failed",
			Details: "The database rejected the credentials or the privilege",
			Fields:  map[string]any{"error_type": "auth"},
		}

	case serverErr.HasErrorCode(codeOutOfDiskSpace):
		return adapter.Classification{
			Code:    errorx.ErrRepoQuotaExceeded,
			Message: "mongo is out of disk space",
			Details: "The database has no room to store the write",
			Fields:  map[string]any{"error_type": "quota"},
		}
	}

	// The server's own text stays in Fields: it quotes the offending values,
	// and Details is serialized to clients.
	return adapter.Classification{
		Code:    errorx.ErrRepoDatabase,
		Message: "mongo returned an error",
		Details: "The database rejected the operation",
		Fields: map[string]any{
			"error_type":             "database",
			adapter.DriverErrorField: serverErr.Error(),
		},
	}
}

// ============================================================================
// Predicates
// ============================================================================

// IsDuplicateKey reports whether err is a unique-index violation — the one
// Mongo write failure that is usually a normal branch rather than an incident.
func IsDuplicateKey(err error) bool { return hasCode(err, errorx.ErrRepoAlreadyExists) }

// IsNotFound reports whether the query matched nothing.
func IsNotFound(err error) bool { return hasCode(err, errorx.ErrRepoNotFound) }

// IsSerializationFailure reports whether err is a write conflict or a transient
// transaction failure, meaning the same operation can simply be run again.
func IsSerializationFailure(err error) bool { return hasCode(err, errorx.ErrRepoSerialization) }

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
