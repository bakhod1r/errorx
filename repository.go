package errorx

// ============================================================================
// Repository Layer Error Codes
// ============================================================================

const (
	// Database errors
	ErrRepoNotFound  = "REPO_NOT_FOUND"
	CodeRepoNotFound = "2001"

	ErrRepoAlreadyExists  = "REPO_ALREADY_EXISTS"
	CodeRepoAlreadyExists = "2002"

	ErrRepoDatabase  = "REPO_DATABASE_ERROR"
	CodeRepoDatabase = "2003"

	ErrRepoTimeout  = "REPO_TIMEOUT"
	CodeRepoTimeout = "2004"

	ErrRepoConnection  = "REPO_CONNECTION_ERROR"
	CodeRepoConnection = "2005"

	ErrRepoTransaction  = "REPO_TRANSACTION_ERROR"
	CodeRepoTransaction = "2006"

	ErrRepoConstraint  = "REPO_CONSTRAINT_VIOLATION"
	CodeRepoConstraint = "2007"

	// ErrRepoSerialization is a lost write race the caller may simply redo:
	// Postgres 40001/40P01, MySQL 1213/1205, a Mongo TransientTransactionError.
	// It is retryable, which is why it must not be folded into
	// ErrRepoTransaction.
	ErrRepoSerialization  = "REPO_SERIALIZATION_FAILURE"
	CodeRepoSerialization = "2008"

	// ErrRepoUnavailable is the store being up but unable to serve right now:
	// failover, replica-set election, connection limit reached.
	ErrRepoUnavailable  = "REPO_UNAVAILABLE"
	CodeRepoUnavailable = "2009"

	// ErrRepoReadOnly is a write sent to a node that only accepts reads:
	// a Redis replica, MySQL --read-only, a Postgres standby.
	ErrRepoReadOnly  = "REPO_READ_ONLY"
	CodeRepoReadOnly = "2010"

	// ErrRepoQuotaExceeded is the store refusing writes for lack of room:
	// disk full, memory limit, storage quota.
	ErrRepoQuotaExceeded  = "REPO_QUOTA_EXCEEDED"
	CodeRepoQuotaExceeded = "2011"

	// ErrRepoUnauthorized is a credential or privilege failure against the
	// store. Never retryable, and never a 401 to the client — it is our
	// misconfiguration, not the caller's.
	ErrRepoUnauthorized  = "REPO_UNAUTHORIZED"
	CodeRepoUnauthorized = "2012"

	ErrRepoUnknown  = "REPO_UNKNOWN_ERROR"
	CodeRepoUnknown = "2099"
)

// Repository error messages
var repoMessages = map[string]string{
	ErrRepoNotFound:      "Record not found in database",
	ErrRepoAlreadyExists: "Record already exists",
	ErrRepoDatabase:      "Database error occurred",
	ErrRepoTimeout:       "Database operation timeout",
	ErrRepoConnection:    "Database connection error",
	ErrRepoTransaction:   "Transaction error",
	ErrRepoConstraint:    "Database constraint violation",
	ErrRepoSerialization: "Concurrent update conflict, operation can be retried",
	ErrRepoUnavailable:   "Database temporarily unavailable",
	ErrRepoReadOnly:      "Database is in read-only mode",
	ErrRepoQuotaExceeded: "Database storage quota exceeded",
	ErrRepoUnauthorized:  "Database authentication failed",
	ErrRepoUnknown:       "Unknown repository error",
}

// NewRepoError creates a new repository error
func NewRepoError(code, message string) *AppError {
	return New(code, message)
}

// WrapRepoError wraps an error as repository error
func WrapRepoError(err error, code, message string) *AppError {
	return Wrap(err, code, message)
}
