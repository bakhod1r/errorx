package postgres

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestHandleError_AllBranches(t *testing.T) {
	// 1. Nil error
	if HandleError(nil, "table", map[string]any{"k": "v"}) != nil {
		t.Fatal("expected nil for nil error")
	}

	// 2. pgx.ErrNoRows with table and with extra
	if res := HandleError(pgx.ErrNoRows, "users", map[string]any{"id": 1}); res == nil {
		t.Fatal("expected non-nil for ErrNoRows")
	}

	// 3. pgx.ErrNoRows without table and without extra
	if res := HandleError(pgx.ErrNoRows, "", nil); res == nil {
		t.Fatal("expected non-nil for ErrNoRows without table")
	}

	// 4. Non-Postgres error with table and extra
	if res := HandleError(errors.New("generic"), "users", map[string]any{"op": "read"}); res == nil {
		t.Fatal("expected non-nil for non-pg error")
	}

	// 5. Non-Postgres error without table and without extra
	if res := HandleError(errors.New("generic"), "", nil); res == nil {
		t.Fatal("expected non-nil for non-pg error without table")
	}

	// 6. Specific constraints with table + extra AND without table + extra
	classes := []string{
		"08000",
		"22000",
		"23505",
		"23503",
		"23502",
		"23514",
		"23000",
		"25000",
		"28000",
		"40000",
		"42000",
		"53000",
		"54000",
		"55000",
		"57000",
		"58000",
		"F0000",
		"HV000",
		"P0000",
		"XX000",
		"99999",
	}

	for _, code := range classes {
		pgErr := &pgconn.PgError{
			Code:           code,
			Message:        "test error message",
			ConstraintName: "test_constraint",
			ColumnName:     "test_column",
			Severity:       "ERROR",
		}

		// With table and extra
		res1 := HandleError(pgErr, "users", map[string]any{"field": "val"})
		if res1 == nil {
			t.Fatalf("expected non-nil for %s with table", code)
		}

		// Without table and without extra
		res2 := HandleError(pgErr, "", nil)
		if res2 == nil {
			t.Fatalf("expected non-nil for %s without table", code)
		}
	}
}

func TestDirectHandlers_AllBranches(t *testing.T) {
	pgErr := &pgconn.PgError{Code: "99999", Message: "direct msg", Severity: "ERROR"}

	_ = handleConnectionError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleConnectionError(pgErr, "", nil)

	_ = handleDataException(pgErr, "table", map[string]any{"k": "v"})
	_ = handleDataException(pgErr, "", nil)

	_ = handleTransactionError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleTransactionError(pgErr, "", nil)

	deadlockErr := &pgconn.PgError{Code: "40P01", Message: "deadlock", Severity: "ERROR"}
	_ = handleTransactionRollback(deadlockErr, "table", map[string]any{"k": "v"})
	_ = handleTransactionRollback(deadlockErr, "", nil)
	_ = handleTransactionRollback(pgErr, "table", map[string]any{"k": "v"})
	_ = handleTransactionRollback(pgErr, "", nil)

	_ = handleAuthError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleAuthError(pgErr, "", nil)

	privErr := &pgconn.PgError{Code: "42501", Message: "priv", Severity: "ERROR"}
	_ = handleSyntaxOrAccessError(privErr, "table", map[string]any{"k": "v"})
	_ = handleSyntaxOrAccessError(privErr, "", nil)
	undefErr := &pgconn.PgError{Code: "42P01", Message: "undef", Severity: "ERROR"}
	_ = handleSyntaxOrAccessError(undefErr, "table", map[string]any{"k": "v"})
	_ = handleSyntaxOrAccessError(undefErr, "", nil)
	_ = handleSyntaxOrAccessError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleSyntaxOrAccessError(pgErr, "", nil)

	_ = handleResourceError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleResourceError(pgErr, "", nil)

	_ = handleProgramLimitError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleProgramLimitError(pgErr, "", nil)

	lockErr := &pgconn.PgError{Code: "55P03", Message: "lock", Severity: "ERROR"}
	_ = handlePrerequisiteError(lockErr, "table", map[string]any{"k": "v"})
	_ = handlePrerequisiteError(lockErr, "", nil)
	_ = handlePrerequisiteError(pgErr, "table", map[string]any{"k": "v"})
	_ = handlePrerequisiteError(pgErr, "", nil)

	cancelErr := &pgconn.PgError{Code: "57014", Message: "cancel", Severity: "ERROR"}
	_ = handleOperatorIntervention(cancelErr, "table", map[string]any{"k": "v"})
	_ = handleOperatorIntervention(cancelErr, "", nil)
	_ = handleOperatorIntervention(pgErr, "table", map[string]any{"k": "v"})
	_ = handleOperatorIntervention(pgErr, "", nil)

	_ = handleSystemError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleSystemError(pgErr, "", nil)

	_ = handleConfigError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleConfigError(pgErr, "", nil)

	_ = handleFDWError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleFDWError(pgErr, "", nil)

	_ = handlePLpgSQLError(pgErr, "table", map[string]any{"k": "v"})
	_ = handlePLpgSQLError(pgErr, "", nil)

	_ = handleInternalError(pgErr, "table", map[string]any{"k": "v"})
	_ = handleInternalError(pgErr, "", nil)
}
