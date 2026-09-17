// Package mysql converts go-sql-driver/mysql failures into an errorx.AppError.
//
// Classification uses the numeric error number on *mysql.MySQLError, never
// error text. The numbers are part of MySQL's documented interface; the
// messages are localized and version-dependent.
//
// MySQL is a store the application owns, so its failures classify into the
// REPO_* codes rather than EXT_* ones.
//
//	import mysqlx "github.com/bakhod1r/errorx/adapter/mysql"
//
//	if err := row.Scan(&u.ID); err != nil {
//		return mysqlx.HandleError(err, "users", map[string]any{"user_id": id})
//	}
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"net"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"

	mysqldriver "github.com/go-sql-driver/mysql"
)

// MySQL server error numbers.
//
// Reference: https://dev.mysql.com/doc/mysql-errors/8.0/en/server-error-reference.html
const (
	numTooManyConnections    = 1040
	numAccessDeniedUser      = 1045
	numNoSuchTable           = 1146
	numLockWaitTimeout       = 1205
	numDeadlock              = 1213
	numCannotAddForeignKey   = 1215
	numRowIsReferenced       = 1216
	numRowIsReferenced2      = 1451
	numNoReferencedRow       = 1452
	numDuplicateEntry        = 1062
	numDuplicateEntryWithKey = 1586
	numDataTooLong           = 1406
	numBadNullError          = 1048
	numCheckConstraint       = 3819
	numReadOnlyMode          = 1290
	numServerShutdown        = 1053
	numQueryInterrupted      = 1317
	numDiskFull              = 1021
	numAccessDeniedForDB     = 1044
	numTableAccessDenied     = 1142
	numColumnAccessDenied    = 1143
	numLockDeadlock          = 1614
)

var spec = adapter.Spec{
	ResourceKey: "table",
	Classify: []adapter.ClassifyFunc{
		classifySQL,
		classifyContext,
		classifyServerNumber,
		classifyNetwork,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrRepoUnknown,
		Message: "mysql operation failed",
	},
}

// HandleError converts a MySQL error into an *errorx.AppError, or returns nil
// if err is nil. table may be empty.
func HandleError(err error, table string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, table, extraFields)
}

// classifySQL handles the database/sql sentinels, which arrive without a
// server error number attached.
func classifySQL(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return adapter.Classification{
			Code:    errorx.ErrRepoNotFound,
			Message: "mysql query returned no rows",
			Details: "The requested record does not exist",
			Fields:  map[string]any{"error_type": "not_found"},
		}, true

	case errors.Is(err, sql.ErrConnDone), errors.Is(err, mysqldriver.ErrInvalidConn):
		return adapter.Classification{
			Code:    errorx.ErrRepoConnection,
			Message: "mysql connection is no longer usable",
			Details: "The database connection was closed",
			Fields:  map[string]any{"error_type": "connection"},
		}, true

	case errors.Is(err, sql.ErrTxDone):
		return adapter.Classification{
			Code:    errorx.ErrRepoTransaction,
			Message: "mysql transaction already finished",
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
			Message: "mysql operation deadline exceeded",
			Details: "The database did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "mysql operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
		}, true
	}
	return adapter.Classification{}, false
}

func classifyServerNumber(err error) (adapter.Classification, bool) {
	var myErr *mysqldriver.MySQLError
	if !errors.As(err, &myErr) || myErr == nil {
		return adapter.Classification{}, false
	}

	c := numberClassification(myErr)
	if c.Fields == nil {
		c.Fields = map[string]any{}
	}
	c.Fields["mysql_errno"] = int(myErr.Number)
	c.Fields["mysql_sqlstate"] = string(myErr.SQLState[:])
	// The server message quotes the value that collided and, for auth
	// failures, the user name. It belongs in Fields, never in Details.
	c.Fields[adapter.DriverErrorField] = myErr.Message
	return c, true
}

//nolint:funlen // a server error-number table; splitting it hides the mapping
func numberClassification(myErr *mysqldriver.MySQLError) adapter.Classification {
	switch myErr.Number {
	case numDuplicateEntry, numDuplicateEntryWithKey:
		return adapter.Classification{
			Code:    errorx.ErrRepoAlreadyExists,
			Message: "mysql duplicate entry",
			Details: "A row with the same unique key already exists",
			Fields:  map[string]any{"error_type": "duplicate"},
		}

	case numRowIsReferenced, numRowIsReferenced2, numNoReferencedRow,
		numCannotAddForeignKey, numBadNullError, numDataTooLong, numCheckConstraint:
		return adapter.Classification{
			Code:    errorx.ErrRepoConstraint,
			Message: "mysql constraint violation",
			Details: "The row violates a database constraint",
			Fields:  map[string]any{"error_type": "constraint"},
		}

	// Deadlock and lock-wait timeout are the two failures MySQL expects the
	// client to retry: the transaction was rolled back through no fault of the
	// statement itself.
	case numDeadlock, numLockDeadlock, numLockWaitTimeout:
		return adapter.Classification{
			Code:    errorx.ErrRepoSerialization,
			Message: "mysql lock conflict",
			Details: "The transaction lost a lock race and can be retried",
			Fields:  map[string]any{"error_type": "serialization"},
		}

	case numTooManyConnections, numServerShutdown:
		return adapter.Classification{
			Code:    errorx.ErrRepoUnavailable,
			Message: "mysql cannot accept the request",
			Details: "The database is shutting down or out of connections",
			Fields:  map[string]any{"error_type": "unavailable"},
		}

	case numReadOnlyMode:
		return adapter.Classification{
			Code:    errorx.ErrRepoReadOnly,
			Message: "mysql is running in read-only mode",
			Details: "The server does not accept writes right now",
			Fields:  map[string]any{"error_type": "readonly"},
		}

	case numAccessDeniedUser, numAccessDeniedForDB,
		numTableAccessDenied, numColumnAccessDenied:
		return adapter.Classification{
			Code:    errorx.ErrRepoUnauthorized,
			Message: "mysql denied access",
			Details: "The database rejected the credentials or the privilege",
			Fields:  map[string]any{"error_type": "auth"},
		}

	case numDiskFull:
		return adapter.Classification{
			Code:    errorx.ErrRepoQuotaExceeded,
			Message: "mysql is out of disk space",
			Details: "The database has no room to store the write",
			Fields:  map[string]any{"error_type": "quota"},
		}

	case numQueryInterrupted:
		return adapter.Classification{
			Code:    errorx.ErrRepoTimeout,
			Message: "mysql query was interrupted",
			Details: "The query was cancelled or timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}

	// A missing table is a migration that did not run. Retrying will not
	// create it, and the wait only delays the real diagnosis.
	case numNoSuchTable:
		return adapter.Classification{
			Code:    errorx.ErrRepoDatabase,
			Message: "mysql table does not exist",
			Details: "The referenced table is missing",
			Fields:  map[string]any{"error_type": "schema"},
		}
	}

	return adapter.Classification{
		Code:    errorx.ErrRepoDatabase,
		Message: "mysql returned an error",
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
			Message: "mysql network timeout",
			Details: "The connection to the database timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	}
	return adapter.Classification{
		Code:    errorx.ErrRepoConnection,
		Message: "mysql network error",
		Details: "Could not reach the database",
		Fields:  map[string]any{"error_type": "connection"},
	}, true
}

// ============================================================================
// Predicates
// ============================================================================

// IsDuplicateEntry reports whether err is a unique-key violation.
func IsDuplicateEntry(err error) bool { return hasCode(err, errorx.ErrRepoAlreadyExists) }

// IsNotFound reports whether the query returned no rows.
func IsNotFound(err error) bool { return hasCode(err, errorx.ErrRepoNotFound) }

// IsDeadlock reports whether the transaction lost a lock race, which MySQL
// expects the client to redo.
func IsDeadlock(err error) bool { return hasCode(err, errorx.ErrRepoSerialization) }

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
