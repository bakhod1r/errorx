package sql_test

import (
	"context"
	stdsql "database/sql"
	"errors"
	"net"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	sqlx "github.com/bakhod1r/errorx/adapter/sql"
)

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       sqlx.HandleError,
		ResourceKey:  "table",
		UnknownErr:   errors.New("pq: some driver-specific failure"),
		FallbackCode: errorx.ErrRepoDatabase,
		Cases: []adaptertest.Case{
			{
				Name:          "no rows",
				Err:           stdsql.ErrNoRows,
				WantCode:      errorx.ErrRepoNotFound,
				WantRetryable: false,
			},
			{
				Name:          "conn done",
				Err:           stdsql.ErrConnDone,
				WantCode:      errorx.ErrRepoConnection,
				WantRetryable: true,
			},
			{
				Name:          "tx done",
				Err:           stdsql.ErrTxDone,
				WantCode:      errorx.ErrRepoTransaction,
				WantRetryable: false,
			},
			{
				Name:          "net timeout",
				Err:           &net.DNSError{IsTimeout: true},
				WantCode:      errorx.ErrRepoTimeout,
				WantRetryable: true,
			},
			{
				Name:          "dial refused",
				Err:           &net.OpError{Op: "dial", Err: errors.New("connection refused")},
				WantCode:      errorx.ErrRepoConnection,
				WantRetryable: true,
			},
		},
	})
}

func TestNotFoundPredicate(t *testing.T) {
	if !sqlx.IsNotFound(stdsql.ErrNoRows) {
		t.Error("IsNotFound(ErrNoRows) = false")
	}
	if sqlx.IsNotFound(errors.New("boom")) {
		t.Error("IsNotFound(other) = true")
	}
	if sqlx.IsNotFound(nil) {
		t.Error("IsNotFound(nil) = true")
	}
}

func TestContextCancellationIsNotADatabaseFault(t *testing.T) {
	appErr := sqlx.HandleError(context.Canceled, "users", nil)

	if appErr.Type != errorx.ErrRepoTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrRepoTimeout)
	}
	if got := appErr.Fields["error_type"]; got != "cancelled" {
		t.Errorf("error_type = %v, want \"cancelled\"", got)
	}
}

// This is the package's real limitation, and it is worth pinning so nobody
// mistakes it for full coverage: a deadlock is the single most worthwhile
// error to retry, and without driver codes this adapter cannot see one.
func TestDriverSpecificErrorsAreOpaque(t *testing.T) {
	deadlock := errors.New("Error 1213: Deadlock found when trying to get lock")

	appErr := sqlx.HandleError(deadlock, "users", nil)
	if appErr.Type != errorx.ErrRepoDatabase {
		t.Errorf("code = %q, want the generic %q", appErr.Type, errorx.ErrRepoDatabase)
	}
	if sqlx.IsRetryable(deadlock) {
		t.Error("IsRetryable = true; this package cannot actually tell, so it must not claim to")
	}
}

// The driver's text still has to reach the logs, just not the client.
func TestDriverTextKeptInternally(t *testing.T) {
	appErr := sqlx.HandleError(errors.New("pq: password authentication failed for user \"admin\""), "users", nil)

	if got, _ := appErr.Fields["driver_error"].(string); got == "" {
		t.Error("driver text was dropped entirely")
	}
	if appErr.Details == "" {
		t.Error("Details is empty")
	}
	if appErr.Details != "The database rejected the operation" {
		t.Errorf("Details = %q, want the fixed client-safe sentence", appErr.Details)
	}
}

func TestOriginalErrorRemainsComparable(t *testing.T) {
	appErr := sqlx.HandleError(stdsql.ErrNoRows, "users", nil)

	if !errors.Is(appErr, stdsql.ErrNoRows) {
		t.Error("errors.Is lost sql.ErrNoRows")
	}
}

func TestClassifiesIntoRepositoryLayer(t *testing.T) {
	appErr := sqlx.HandleError(stdsql.ErrNoRows, "users", nil)

	if got := errorx.GetLayer(appErr.Type); got != errorx.LayerRepository {
		t.Errorf("layer = %v, want %v", got, errorx.LayerRepository)
	}
}
