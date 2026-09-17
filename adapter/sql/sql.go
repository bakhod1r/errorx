// Package sql converts database/sql failures into an errorx.AppError without
// depending on any driver.
//
// It is the fallback for stores errorx has no dedicated adapter for. It knows
// only what the standard library exposes — the sql sentinels, context
// cancellation, and network failures — so it cannot tell a duplicate key from a
// deadlock. Where a dedicated adapter exists (postgres, mysql, clickhouse), use
// it: the difference between "retry this" and "this will never work" lives in
// the driver's own error codes, and this package cannot see them.
//
//	import sqlx "github.com/bakhod1r/errorx/adapter/sql"
//
//	if err := row.Scan(&u.ID); err != nil {
//		return sqlx.HandleError(err, "users", nil)
//	}
package sql

import (
	"context"
	stdsql "database/sql"
	"errors"
	"net"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"
)

var spec = adapter.Spec{
	ResourceKey: "table",
	Classify: []adapter.ClassifyFunc{
		classifySentinel,
		classifyContext,
		classifyNetwork,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrRepoDatabase,
		Message: "database operation failed",
		Details: "The database rejected the operation",
	},
}

// HandleError converts a database/sql error into an *errorx.AppError, or
// returns nil if err is nil. table may be empty.
func HandleError(err error, table string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, table, extraFields)
}

func classifySentinel(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, stdsql.ErrNoRows):
		return adapter.Classification{
			Code:    errorx.ErrRepoNotFound,
			Message: "query returned no rows",
			Details: "The requested record does not exist",
			Fields:  map[string]any{"error_type": "not_found"},
		}, true

	case errors.Is(err, stdsql.ErrConnDone):
		return adapter.Classification{
			Code:    errorx.ErrRepoConnection,
			Message: "database connection is no longer usable",
			Details: "The database connection was closed",
			Fields:  map[string]any{"error_type": "connection"},
		}, true

	case errors.Is(err, stdsql.ErrTxDone):
		return adapter.Classification{
			Code:    errorx.ErrRepoTransaction,
			Message: "transaction already finished",
			Details: "The transaction was already committed or rolled back",
			Fields:  map[string]any{"error_type": "transaction"},
		}, true
	}
	return adapter.Classification{}, false
}

func classifyContext(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "database operation deadline exceeded",
			Details: "The database did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "database operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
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
			Code:    errorx.ErrRepoTimeout,
			Message: "database network timeout",
			Details: "The connection to the database timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	}
	return adapter.Classification{
		Code:    errorx.ErrRepoConnection,
		Message: "database network error",
		Details: "Could not reach the database",
		Fields:  map[string]any{"error_type": "connection"},
	}, true
}

// IsNotFound reports whether the query returned no rows.
func IsNotFound(err error) bool {
	appErr := HandleError(err, "", nil)
	return appErr != nil && appErr.Type == errorx.ErrRepoNotFound
}

// IsRetryable reports whether err is worth retrying, according to the registry
// policy of the code it classifies into.
//
// Without driver codes this can only recognize connection and timeout
// failures. A deadlock, which is the most worthwhile thing to retry, reaches
// here as an opaque driver error and reports false.
func IsRetryable(err error) bool {
	appErr := HandleError(err, "", nil)
	return appErr != nil && appErr.IsRetryable()
}
