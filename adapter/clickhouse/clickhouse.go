// Package clickhouse converts clickhouse-go failures into an errorx.AppError.
//
// Classification uses the numeric code on *clickhouse.Exception. ClickHouse
// assigns those centrally in ErrorCodes.cpp and they are stable; the
// accompanying message is not, and often embeds query text.
//
// ClickHouse is a store the application owns, so its failures classify into the
// REPO_* codes rather than EXT_* ones.
//
//	import chx "github.com/bakhod1r/errorx/adapter/clickhouse"
//
//	if err := conn.Exec(ctx, query); err != nil {
//		return chx.HandleError(err, "events", map[string]any{"batch": n})
//	}
package clickhouse

import (
	"context"
	"errors"
	"net"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"

	chdriver "github.com/ClickHouse/clickhouse-go/v2"
)

// ClickHouse server error codes.
//
// Reference: https://github.com/ClickHouse/ClickHouse/blob/master/src/Common/ErrorCodes.cpp
const (
	codeUnknownTable               = 60
	codeUnknownIdentifier          = 47
	codeSyntaxError                = 62
	codeTypeMismatch               = 53
	codeIllegalTypeOfArgument      = 43
	codeNoSuchColumnInTable        = 16
	codeTimeoutExceeded            = 159
	codeSocketTimeout              = 209
	codeNetworkError               = 210
	codeTooManySimultaneousQueries = 202
	codeTooManyParts               = 252
	codeMemoryLimitExceeded        = 241
	codeNotEnoughSpace             = 243
	codeCannotAllocateMemory       = 173
	codeAuthenticationFailed       = 516
	codeUnknownUser                = 192
	codeWrongPassword              = 193
	codeRequiredPassword           = 194
	codeAccessDenied               = 497
	codeReadonly                   = 164
	codeTableIsReadOnly            = 242
	codeAllConnectionTriesFailed   = 279
	codeNoRemoteShardAvailable     = 519
	codeAbortedQuery               = 394
	codeDuplicateColumn            = 15
	codeViolatedConstraint         = 469
)

var spec = adapter.Spec{
	ResourceKey: "table",
	Classify: []adapter.ClassifyFunc{
		classifyContext,
		classifyException,
		classifyNetwork,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrRepoUnknown,
		Message: "clickhouse operation failed",
	},
}

// HandleError converts a clickhouse-go error into an *errorx.AppError, or
// returns nil if err is nil. table may be empty.
func HandleError(err error, table string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, table, extraFields)
}

func classifyContext(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "clickhouse operation deadline exceeded",
			Details: "The database did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "clickhouse operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
		}, true
	}
	return adapter.Classification{}, false
}

func classifyException(err error) (adapter.Classification, bool) {
	var ex *chdriver.Exception
	if !errors.As(err, &ex) || ex == nil {
		return adapter.Classification{}, false
	}

	c := exceptionClassification(ex)
	if c.Fields == nil {
		c.Fields = map[string]any{}
	}
	c.Fields["clickhouse_code"] = int(ex.Code)
	if ex.Name != "" {
		c.Fields["clickhouse_name"] = ex.Name
	}
	// The exception message embeds the failing query, which can contain the
	// data being inserted. It never goes into the client-facing Details.
	c.Fields[adapter.DriverErrorField] = ex.Message
	return c, true
}

//nolint:funlen // a server error-code table; splitting it hides the mapping
func exceptionClassification(ex *chdriver.Exception) adapter.Classification {
	switch ex.Code {
	// The server is saturated. Backing off is exactly the right response, and
	// it is why these must not be lumped in with permanent failures.
	case codeTooManySimultaneousQueries, codeTooManyParts,
		codeAllConnectionTriesFailed, codeNoRemoteShardAvailable:
		return adapter.Classification{
			Code:    errorx.ErrRepoUnavailable,
			Message: "clickhouse is overloaded or unreachable",
			Details: "The database cannot serve the request right now",
			Fields:  map[string]any{"error_type": "unavailable"},
		}

	case codeTimeoutExceeded, codeSocketTimeout, codeAbortedQuery:
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "clickhouse query exceeded its time limit",
			Details: "The database query took too long",
			Fields:  map[string]any{"error_type": "timeout"},
		}

	case codeNetworkError:
		return adapter.Classification{
			Code:    errorx.ErrRepoConnection,
			Message: "clickhouse network error",
			Details: "Could not reach the database",
			Fields:  map[string]any{"error_type": "connection"},
		}

	// Memory limits usually clear once the concurrent load does, so they are
	// worth one more attempt rather than an immediate hard failure.
	case codeMemoryLimitExceeded, codeCannotAllocateMemory:
		return adapter.Classification{
			Code:    errorx.ErrRepoUnavailable,
			Message: "clickhouse exceeded its memory limit",
			Details: "The database ran out of memory for this query",
			Fields:  map[string]any{"error_type": "memory"},
		}

	case codeNotEnoughSpace:
		return adapter.Classification{
			Code:    errorx.ErrRepoQuotaExceeded,
			Message: "clickhouse is out of disk space",
			Details: "The database has no room to store the write",
			Fields:  map[string]any{"error_type": "quota"},
		}

	case codeReadonly, codeTableIsReadOnly:
		return adapter.Classification{
			Code:    errorx.ErrRepoReadOnly,
			Message: "clickhouse is in read-only mode",
			Details: "The database does not accept writes right now",
			Fields:  map[string]any{"error_type": "readonly"},
		}

	case codeAuthenticationFailed, codeUnknownUser, codeWrongPassword,
		codeRequiredPassword, codeAccessDenied:
		return adapter.Classification{
			Code:    errorx.ErrRepoUnauthorized,
			Message: "clickhouse denied access",
			Details: "The database rejected the credentials or the privilege",
			Fields:  map[string]any{"error_type": "auth"},
		}

	case codeViolatedConstraint, codeDuplicateColumn:
		return adapter.Classification{
			Code:    errorx.ErrRepoConstraint,
			Message: "clickhouse constraint violation",
			Details: "The row violates a database constraint",
			Fields:  map[string]any{"error_type": "constraint"},
		}

	// A schema or query fault: the statement is wrong, so it stays wrong.
	case codeUnknownTable, codeUnknownIdentifier, codeNoSuchColumnInTable,
		codeSyntaxError, codeTypeMismatch, codeIllegalTypeOfArgument:
		return adapter.Classification{
			Code:    errorx.ErrRepoDatabase,
			Message: "clickhouse rejected the query",
			Details: "The query does not match the database schema",
			Fields:  map[string]any{"error_type": "schema"},
		}
	}

	return adapter.Classification{
		Code:    errorx.ErrRepoDatabase,
		Message: "clickhouse returned an error",
		Details: "The database rejected the operation",
		Fields:  map[string]any{"error_type": "database"},
	}
}

func classifyNetwork(err error) (adapter.Classification, bool) {
	var netErr net.Error
	if !errors.As(err, &netErr) {
		return adapter.Classification{}, false
	}

	if netErr.Timeout() {
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "clickhouse network timeout",
			Details: "The connection to the database timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	}
	return adapter.Classification{
		Code:    errorx.ErrRepoConnection,
		Message: "clickhouse network error",
		Details: "Could not reach the database",
		Fields:  map[string]any{"error_type": "connection"},
	}, true
}

// ============================================================================
// Predicates
// ============================================================================

// IsOverloaded reports whether the server is saturated rather than broken —
// too many queries, too many parts, no shard available. Backing off helps.
func IsOverloaded(err error) bool { return hasCode(err, errorx.ErrRepoUnavailable) }

// IsSchemaError reports whether the query does not match the schema, which no
// amount of retrying fixes.
func IsSchemaError(err error) bool {
	appErr := HandleError(err, "", nil)
	if appErr == nil {
		return false
	}
	return appErr.Fields["error_type"] == "schema"
}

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
