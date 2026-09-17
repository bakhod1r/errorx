package postgres_test

import (
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	pgx "github.com/bakhod1r/errorx/adapter/postgres"

	"github.com/jackc/pgx/v5/pgconn"
)

func pgErr(code, message string) *pgconn.PgError {
	return &pgconn.PgError{Code: code, Severity: "ERROR", Message: message}
}

// The postgres adapter predates the shared Spec, so it runs the same
// conformance suite the newer adapters do — most importantly the check that
// server text never reaches the client-facing Details, which Postgres messages
// violate loudly: they quote constraint, column, and table names.
func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:          pgx.HandleError,
		ResourceKey:     "table",
		UnknownErr:      errors.New("something pgx never returns"),
		FallbackCode:    errorx.ErrRepoDatabase,
		SkipSourceCheck: true,
		Cases: []adaptertest.Case{
			{
				Name:          "unique violation",
				Err:           pgErr("23505", `duplicate key value violates unique constraint "users_email_key"`),
				WantCode:      errorx.ErrRepoAlreadyExists,
				WantRetryable: false,
			},
			{
				Name:          "foreign key violation",
				Err:           pgErr("23503", `insert violates foreign key constraint "orders_user_id_fkey"`),
				WantCode:      errorx.ErrRepoConstraint,
				WantRetryable: false,
			},
			{
				Name:          "not null violation",
				Err:           pgErr("23502", `null value in column "email" violates not-null constraint`),
				WantCode:      errorx.ErrRepoConstraint,
				WantRetryable: false,
			},
		},
	})
}

// The schema is not the client's business. A unique-violation message names the
// index, which names the table and the column.
func TestConstraintNameStaysInternal(t *testing.T) {
	const msg = `duplicate key value violates unique constraint "users_email_key"`

	appErr := pgx.HandleError(pgErr("23505", msg), "users", nil)

	if appErr.Details == msg {
		t.Errorf("Details echoes the server message verbatim: %q", appErr.Details)
	}
	if got := appErr.Fields["driver_error"]; got != msg {
		t.Errorf("driver_error = %v, want the server message kept internally", got)
	}
}
