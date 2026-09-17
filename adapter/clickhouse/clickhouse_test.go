package clickhouse_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	chx "github.com/bakhod1r/errorx/adapter/clickhouse"

	chdriver "github.com/ClickHouse/clickhouse-go/v2"
)

func chErr(code int32, name, msg string) *chdriver.Exception {
	return &chdriver.Exception{Code: code, Name: name, Message: msg}
}

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       chx.HandleError,
		ResourceKey:  "table",
		UnknownErr:   errors.New("something the driver never returns"),
		FallbackCode: errorx.ErrRepoUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "too many simultaneous queries",
				Err:           chErr(202, "TOO_MANY_SIMULTANEOUS_QUERIES", "Too many simultaneous queries"),
				WantCode:      errorx.ErrRepoUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "too many parts",
				Err:           chErr(252, "TOO_MANY_PARTS", "Too many parts"),
				WantCode:      errorx.ErrRepoUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "timeout exceeded",
				Err:           chErr(159, "TIMEOUT_EXCEEDED", "Timeout exceeded"),
				WantCode:      errorx.ErrRepoTimeout,
				WantRetryable: true,
			},
			{
				Name:          "memory limit exceeded",
				Err:           chErr(241, "MEMORY_LIMIT_EXCEEDED", "Memory limit exceeded"),
				WantCode:      errorx.ErrRepoUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "not enough space",
				Err:           chErr(243, "NOT_ENOUGH_SPACE", "Not enough space"),
				WantCode:      errorx.ErrRepoQuotaExceeded,
				WantRetryable: false,
			},
			{
				Name:          "readonly",
				Err:           chErr(164, "READONLY", "Cannot execute query in readonly mode"),
				WantCode:      errorx.ErrRepoReadOnly,
				WantRetryable: true,
			},
			{
				Name:          "authentication failed",
				Err:           chErr(516, "AUTHENTICATION_FAILED", "Authentication failed"),
				WantCode:      errorx.ErrRepoUnauthorized,
				WantRetryable: false,
			},
			{
				Name:          "unknown table",
				Err:           chErr(60, "UNKNOWN_TABLE", "Table default.events does not exist"),
				WantCode:      errorx.ErrRepoDatabase,
				WantRetryable: false,
			},
			{
				Name:          "network error",
				Err:           chErr(210, "NETWORK_ERROR", "Connection reset"),
				WantCode:      errorx.ErrRepoConnection,
				WantRetryable: true,
			},
		},
	})
}

// Saturation is temporary by definition. Treating it as permanent turns a load
// spike into dropped writes.
func TestOverloadIsRetryable(t *testing.T) {
	for _, err := range []error{
		chErr(202, "TOO_MANY_SIMULTANEOUS_QUERIES", "Too many simultaneous queries"),
		chErr(252, "TOO_MANY_PARTS", "Too many parts"),
		chErr(241, "MEMORY_LIMIT_EXCEEDED", "Memory limit exceeded"),
	} {
		if !chx.IsOverloaded(err) {
			t.Errorf("IsOverloaded(%v) = false", err)
		}
		if !chx.IsRetryable(err) {
			t.Errorf("IsRetryable(%v) = false; saturation clears on its own", err)
		}
	}
}

// A query that does not match the schema will not match it on the retry.
func TestSchemaErrorIsNotRetryable(t *testing.T) {
	err := chErr(60, "UNKNOWN_TABLE", "Table default.events does not exist")

	if !chx.IsSchemaError(err) {
		t.Error("IsSchemaError = false")
	}
	if chx.IsRetryable(err) {
		t.Error("IsRetryable(UNKNOWN_TABLE) = true; the table will not appear on its own")
	}
	if chx.IsSchemaError(nil) {
		t.Error("IsSchemaError(nil) = true")
	}
}

// The exception message embeds the failing query, and an INSERT's query text
// contains the data being written.
func TestQueryTextStaysOutOfDetails(t *testing.T) {
	msg := "Cannot parse input: INSERT INTO users VALUES ('secret@example.com', 'hunter2')"
	appErr := chx.HandleError(chErr(27, "CANNOT_PARSE_INPUT_ASSERTION_FAILED", msg), "users", nil)

	if strings.Contains(appErr.Details, "hunter2") {
		t.Errorf("Details = %q leaks the query text to clients", appErr.Details)
	}
	if got := appErr.Fields["driver_error"]; got != msg {
		t.Errorf("driver_error = %v, want the server message kept internally", got)
	}
}

func TestExceptionCodeRecorded(t *testing.T) {
	appErr := chx.HandleError(chErr(241, "MEMORY_LIMIT_EXCEEDED", "Memory limit exceeded"), "events", nil)

	if got := appErr.Fields["clickhouse_code"]; got != 241 {
		t.Errorf("clickhouse_code = %v, want 241", got)
	}
	if got := appErr.Fields["clickhouse_name"]; got != "MEMORY_LIMIT_EXCEEDED" {
		t.Errorf("clickhouse_name = %v, want the symbolic name", got)
	}
}

func TestContextCancellationIsNotADatabaseFault(t *testing.T) {
	appErr := chx.HandleError(context.Canceled, "events", nil)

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
			if got := chx.HandleError(c.err, "events", nil).Type; got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

func TestUnmappedCodeIsDatabaseError(t *testing.T) {
	got := chx.HandleError(chErr(9999, "SOMETHING_NEW", "a code we do not map"), "events", nil)

	if got.Type != errorx.ErrRepoDatabase {
		t.Errorf("code = %q, want %q", got.Type, errorx.ErrRepoDatabase)
	}
	if got.Fields["driver_error"] == nil {
		t.Error("the server's own message was dropped")
	}
}

func TestOriginalErrorRemainsComparable(t *testing.T) {
	appErr := chx.HandleError(chErr(60, "UNKNOWN_TABLE", "missing"), "events", nil)

	var recovered *chdriver.Exception
	if !errors.As(appErr, &recovered) {
		t.Fatal("errors.As lost the *clickhouse.Exception")
	}
	if recovered.Code != 60 {
		t.Errorf("recovered code %d, want 60", recovered.Code)
	}
}

func TestClassifiesIntoRepositoryLayer(t *testing.T) {
	appErr := chx.HandleError(chErr(241, "MEMORY_LIMIT_EXCEEDED", "oom"), "events", nil)

	if got := errorx.GetLayer(appErr.Type); got != errorx.LayerRepository {
		t.Errorf("layer = %v, want %v", got, errorx.LayerRepository)
	}
}
