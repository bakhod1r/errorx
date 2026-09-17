package mysql_test

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	mysqlx "github.com/bakhod1r/errorx/adapter/mysql"

	mysqldriver "github.com/go-sql-driver/mysql"
)

func myErr(number uint16, sqlState, msg string) *mysqldriver.MySQLError {
	e := &mysqldriver.MySQLError{Number: number, Message: msg}
	copy(e.SQLState[:], sqlState)
	return e
}

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       mysqlx.HandleError,
		ResourceKey:  "table",
		UnknownErr:   errors.New("something the driver never returns"),
		FallbackCode: errorx.ErrRepoUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "no rows",
				Err:           sql.ErrNoRows,
				WantCode:      errorx.ErrRepoNotFound,
				WantRetryable: false,
			},
			{
				Name:          "duplicate entry",
				Err:           myErr(1062, "23000", "Duplicate entry 'a@b.c' for key 'email'"),
				WantCode:      errorx.ErrRepoAlreadyExists,
				WantRetryable: false,
			},
			{
				Name:          "foreign key violation",
				Err:           myErr(1452, "23000", "Cannot add or update a child row"),
				WantCode:      errorx.ErrRepoConstraint,
				WantRetryable: false,
			},
			{
				Name:          "deadlock",
				Err:           myErr(1213, "40001", "Deadlock found when trying to get lock"),
				WantCode:      errorx.ErrRepoSerialization,
				WantRetryable: true,
			},
			{
				Name:          "lock wait timeout",
				Err:           myErr(1205, "HY000", "Lock wait timeout exceeded"),
				WantCode:      errorx.ErrRepoSerialization,
				WantRetryable: true,
			},
			{
				Name:          "too many connections",
				Err:           myErr(1040, "08004", "Too many connections"),
				WantCode:      errorx.ErrRepoUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "read only",
				Err:           myErr(1290, "HY000", "The MySQL server is running with the --read-only option"),
				WantCode:      errorx.ErrRepoReadOnly,
				WantRetryable: true,
			},
			{
				Name:          "access denied",
				Err:           myErr(1045, "28000", "Access denied for user 'app'"),
				WantCode:      errorx.ErrRepoUnauthorized,
				WantRetryable: false,
			},
			{
				Name:          "disk full",
				Err:           myErr(1021, "HY000", "Disk full"),
				WantCode:      errorx.ErrRepoQuotaExceeded,
				WantRetryable: false,
			},
		},
	})
}

// A deadlock is MySQL rolling back a transaction that did nothing wrong. It is
// the canonical retry case, and classifying it as a plain transaction error
// would make the library refuse to retry it.
func TestDeadlockIsRetryable(t *testing.T) {
	err := myErr(1213, "40001", "Deadlock found when trying to get lock; try restarting transaction")

	if !mysqlx.IsDeadlock(err) {
		t.Error("IsDeadlock = false")
	}
	if !mysqlx.IsRetryable(err) {
		t.Error("IsRetryable(deadlock) = true expected; MySQL itself says to restart the transaction")
	}
}

// A missing table means a migration did not run. Retrying spends the whole
// backoff budget before surfacing that.
func TestMissingTableIsNotRetryable(t *testing.T) {
	err := myErr(1146, "42S02", "Table 'app.users' doesn't exist")

	appErr := mysqlx.HandleError(err, "users", nil)
	if appErr.IsRetryable() {
		t.Error("IsRetryable(missing table) = true; a migration will not run itself")
	}
	if got := appErr.Fields["error_type"]; got != "schema" {
		t.Errorf("error_type = %v, want \"schema\"", got)
	}
}

func TestErrorNumberAndSQLStateRecorded(t *testing.T) {
	appErr := mysqlx.HandleError(myErr(1062, "23000", "Duplicate entry"), "users", nil)

	if got := appErr.Fields["mysql_errno"]; got != 1062 {
		t.Errorf("mysql_errno = %v, want 1062", got)
	}
	if got := appErr.Fields["mysql_sqlstate"]; got != "23000" {
		t.Errorf("mysql_sqlstate = %v, want \"23000\"", got)
	}
	// The server message quotes the colliding value, so it must stay in Fields
	// and out of the client-facing Details.
	if got := appErr.Fields["driver_error"]; got != "Duplicate entry" {
		t.Errorf("driver_error = %v, want the server's message", got)
	}
	if strings.Contains(appErr.Details, "Duplicate entry") {
		t.Errorf("Details = %q leaks the server message to clients", appErr.Details)
	}
}

func TestDuplicatePredicate(t *testing.T) {
	if !mysqlx.IsDuplicateEntry(myErr(1062, "23000", "Duplicate entry")) {
		t.Error("IsDuplicateEntry(1062) = false")
	}
	if mysqlx.IsDuplicateEntry(myErr(1452, "23000", "FK")) {
		t.Error("IsDuplicateEntry(1452) = true")
	}
	if mysqlx.IsDuplicateEntry(nil) {
		t.Error("IsDuplicateEntry(nil) = true")
	}
}

func TestNotFoundPredicate(t *testing.T) {
	if !mysqlx.IsNotFound(sql.ErrNoRows) {
		t.Error("IsNotFound(sql.ErrNoRows) = false")
	}
	if mysqlx.IsRetryable(sql.ErrNoRows) {
		t.Error("IsRetryable(ErrNoRows) = true; the row will still be absent")
	}
}

func TestSQLSentinels(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"conn done", sql.ErrConnDone, errorx.ErrRepoConnection},
		{"tx done", sql.ErrTxDone, errorx.ErrRepoTransaction},
		{"invalid conn", mysqldriver.ErrInvalidConn, errorx.ErrRepoConnection},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := mysqlx.HandleError(c.err, "users", nil).Type; got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

func TestContextCancellationIsNotADatabaseFault(t *testing.T) {
	appErr := mysqlx.HandleError(context.Canceled, "users", nil)

	if appErr.Type != errorx.ErrRepoTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrRepoTimeout)
	}
	if got := appErr.Fields["error_type"]; got != "cancelled" {
		t.Errorf("error_type = %v, want \"cancelled\"", got)
	}
}

func TestNetworkErrorsClassified(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"dial refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, errorx.ErrRepoConnection},
		{"net timeout", &net.DNSError{IsTimeout: true}, errorx.ErrRepoTimeout},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := mysqlx.HandleError(c.err, "users", nil).Type; got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

func TestUnmappedNumberIsDatabaseError(t *testing.T) {
	got := mysqlx.HandleError(myErr(9999, "HY000", "a number we do not map"), "users", nil)

	if got.Type != errorx.ErrRepoDatabase {
		t.Errorf("code = %q, want %q", got.Type, errorx.ErrRepoDatabase)
	}
	if got.Fields["driver_error"] == nil {
		t.Error("the server's own message was dropped")
	}
}

func TestOriginalErrorRemainsComparable(t *testing.T) {
	appErr := mysqlx.HandleError(myErr(1062, "23000", "Duplicate entry"), "users", nil)

	var recovered *mysqldriver.MySQLError
	if !errors.As(appErr, &recovered) {
		t.Fatal("errors.As lost the *mysql.MySQLError")
	}
	if recovered.Number != 1062 {
		t.Errorf("recovered errno %d, want 1062", recovered.Number)
	}
}

func TestClassifiesIntoRepositoryLayer(t *testing.T) {
	appErr := mysqlx.HandleError(myErr(1062, "23000", "Duplicate entry"), "users", nil)

	if got := errorx.GetLayer(appErr.Type); got != errorx.LayerRepository {
		t.Errorf("layer = %v, want %v", got, errorx.LayerRepository)
	}
}
