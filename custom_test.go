package errorx

import (
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRegisterErrorAnswersLikeABuiltinCode(t *testing.T) {
	const code = "TEST_WALLET_INSUFFICIENT_FUNDS"
	t.Cleanup(func() { UnregisterError(code) })

	require.False(t, IsRegistered(code))

	err := RegisterError(CustomError{
		Code:        code,
		Numeric:     "60001",
		HTTPStatus:  409,
		Severity:    SeverityHigh,
		Category:    CategoryBusiness,
		Layer:       LayerDomain,
		ServiceCode: ErrServiceBusinessRule,
		Retry:       RetryPolicy{Retryable: true, RetryAfter: 5, MaxRetries: 3},
		Message: UserMessage{
			En: "Your balance is too low for this transfer.",
			Uz: "Balansingiz bu o'tkazma uchun yetarli emas.",
			Ru: "На балансе недостаточно средств для перевода.",
		},
	})
	require.NoError(t, err)

	require.True(t, IsRegistered(code))
	require.Equal(t, "60001", GetNumericCode(code))
	require.Equal(t, 409, GetHTTPStatus(code))
	require.Equal(t, SeverityHigh, GetSeverity(code))
	require.Equal(t, CategoryBusiness, GetCategory(code))
	require.Equal(t, LayerDomain, GetLayer(code))
	require.Equal(t, ErrServiceBusinessRule, GetDomainServiceCode(code))
	require.True(t, IsRetryable(code))
	require.Equal(t, 3, GetRetryPolicy(code).MaxRetries)
	require.Equal(t, "На балансе недостаточно средств для перевода.", GetUserMessage(code, "ru"))

	appErr := New(code, "transfer rejected")
	require.Equal(t, code, appErr.Type)
	require.Equal(t, "60001", appErr.Code)
	require.Equal(t, 409, appErr.HTTPStatus)
	require.Equal(t, "Your balance is too low for this transfer.", appErr.UserMsg)
	require.True(t, IsDomainError(appErr))

	// The developer message must not reach the client.
	rec := httptest.NewRecorder()
	_ = WriteProblem(rec, appErr, "/wallet/transfer")
	require.Equal(t, 409, rec.Code)
	require.NotContains(t, rec.Body.String(), "transfer rejected")
	require.Contains(t, rec.Body.String(), "balance is too low")
}

func TestRegisterErrorAppliesDefaults(t *testing.T) {
	const code = "SERVICE_TEST_DEFAULTED"
	t.Cleanup(func() { UnregisterError(code) })

	require.NoError(t, RegisterError(CustomError{
		Code:    code,
		Numeric: "60002",
		Message: UserMessage{En: "Something went wrong."},
	}))

	def, ok := LookupError(code)
	require.True(t, ok)
	require.Equal(t, defaultCustomHTTPStatus, def.HTTPStatus)
	require.Equal(t, defaultCustomSeverity, def.Severity)
	require.Equal(t, defaultCustomCategory, def.Category)
	// Layer left empty falls back to the prefix rule, same as GetLayer.
	require.Equal(t, LayerService, def.Layer)
}

func TestRegisterErrorRejectsBadDefinitions(t *testing.T) {
	valid := CustomError{Code: "TEST_VALID", Numeric: "60003", Message: UserMessage{En: "ok"}}

	cases := map[string]struct {
		def  CustomError
		want string
	}{
		"empty code": {
			def:  CustomError{Numeric: "60003", Message: UserMessage{En: "ok"}},
			want: "empty code",
		},
		"whitespace in code": {
			def:  CustomError{Code: "TEST BAD", Numeric: "60003", Message: UserMessage{En: "ok"}},
			want: "must not contain whitespace",
		},
		"no numeric": {
			def:  CustomError{Code: "TEST_NO_NUMERIC", Message: UserMessage{En: "ok"}},
			want: "numeric code is required",
		},
		"non-integer numeric": {
			def:  CustomError{Code: "TEST_BAD_NUMERIC", Numeric: "60-03", Message: UserMessage{En: "ok"}},
			want: "is not an integer",
		},
		"numeric owned by a built-in code": {
			def:  CustomError{Code: "TEST_DUP", Numeric: CodeNotFound, Message: UserMessage{En: "ok"}},
			want: "already used by",
		},
		"no English message": {
			def:  CustomError{Code: "TEST_NO_EN", Numeric: "60003", Message: UserMessage{Uz: "xato"}},
			want: "Message.En is required",
		},
		"impossible status": {
			def:  CustomError{Code: "TEST_BAD_STATUS", Numeric: "60003", HTTPStatus: 42, Message: UserMessage{En: "ok"}},
			want: "not a valid status code",
		},
		"retryable with no attempts": {
			def: CustomError{Code: "TEST_NO_ATTEMPTS", Numeric: "60003", Message: UserMessage{En: "ok"},
				Retry: RetryPolicy{Retryable: true}},
			want: "allows 0 attempts",
		},
		"attempts without retryable": {
			def: CustomError{Code: "TEST_ORPHAN_ATTEMPTS", Numeric: "60003", Message: UserMessage{En: "ok"},
				Retry: RetryPolicy{MaxRetries: 3}},
			want: "declares 3 attempts",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := RegisterError(tc.def)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.want)
			require.False(t, IsRegistered(tc.def.Code), "a rejected code must not be registered")
		})
	}

	// The valid definition still registers, so the rejections above are about
	// the definitions and not about registration being broken.
	t.Cleanup(func() { UnregisterError(valid.Code) })
	require.NoError(t, RegisterError(valid))
}

func TestRegisterErrorOverwritesSameCode(t *testing.T) {
	const code = "TEST_OVERWRITE"
	t.Cleanup(func() { UnregisterError(code) })

	require.NoError(t, RegisterError(CustomError{
		Code: code, Numeric: "60010", HTTPStatus: 400, Message: UserMessage{En: "first"},
	}))
	// Re-registering the same code with the same numeric is how a definition is
	// adjusted, so it must not trip the duplicate-numeric check.
	require.NoError(t, RegisterError(CustomError{
		Code: code, Numeric: "60010", HTTPStatus: 422, Message: UserMessage{En: "second"},
	}))

	require.Equal(t, 422, GetHTTPStatus(code))
	require.Equal(t, "second", GetUserMessage(code, "en"))
}

func TestRegisterErrorsIsAtomic(t *testing.T) {
	good := CustomError{Code: "TEST_BATCH_GOOD", Numeric: "60020", Message: UserMessage{En: "ok"}}
	bad := CustomError{Code: "TEST_BATCH_BAD", Numeric: "not-a-number", Message: UserMessage{En: "ok"}}
	t.Cleanup(func() {
		UnregisterError(good.Code)
		UnregisterError(bad.Code)
	})

	err := RegisterErrors(good, bad)
	require.Error(t, err)
	require.False(t, IsRegistered(good.Code), "a rejected batch must register nothing")

	require.NoError(t, RegisterErrors(good))
	require.True(t, IsRegistered(good.Code))
}

func TestRegisterErrorsRejectsCollisionInsideBatch(t *testing.T) {
	a := CustomError{Code: "TEST_BATCH_A", Numeric: "60030", Message: UserMessage{En: "a"}}
	b := CustomError{Code: "TEST_BATCH_B", Numeric: "60030", Message: UserMessage{En: "b"}}
	t.Cleanup(func() {
		UnregisterError(a.Code)
		UnregisterError(b.Code)
	})

	err := RegisterErrors(a, b)
	require.Error(t, err)
	require.Contains(t, err.Error(), "claimed by")
	require.False(t, IsRegistered(a.Code))
	require.False(t, IsRegistered(b.Code))
}

func TestMustRegisterErrorPanicsOnBadDefinition(t *testing.T) {
	require.Panics(t, func() {
		MustRegisterError(CustomError{Code: "TEST_PANIC", Message: UserMessage{En: "ok"}})
	})

	t.Cleanup(func() { UnregisterError("TEST_MUST_OK") })
	require.NotPanics(t, func() {
		MustRegisterError(CustomError{Code: "TEST_MUST_OK", Numeric: "60040", Message: UserMessage{En: "ok"}})
	})
}

func TestMustRegisterErrorsPanicsOnBadBatch(t *testing.T) {
	t.Cleanup(func() {
		UnregisterError("TEST_MUST_BATCH_ONE")
		UnregisterError("TEST_MUST_BATCH_TWO")
	})

	// The batch is atomic, so a bad second definition must leave the first
	// unregistered rather than half-applied.
	require.Panics(t, func() {
		MustRegisterErrors(
			CustomError{Code: "TEST_MUST_BATCH_ONE", Numeric: "60060", Message: UserMessage{En: "ok"}},
			CustomError{Code: "TEST_MUST_BATCH_TWO", Numeric: "not-a-number", Message: UserMessage{En: "ok"}},
		)
	})
	require.False(t, IsRegistered("TEST_MUST_BATCH_ONE"))

	require.NotPanics(t, func() {
		MustRegisterErrors(
			CustomError{Code: "TEST_MUST_BATCH_ONE", Numeric: "60060", Message: UserMessage{En: "ok"}},
			CustomError{Code: "TEST_MUST_BATCH_TWO", Numeric: "60061", Message: UserMessage{En: "ok"}},
		)
	})
	require.True(t, IsRegistered("TEST_MUST_BATCH_ONE"))
	require.True(t, IsRegistered("TEST_MUST_BATCH_TWO"))
}

// A code registered with no layer is listed under "General", the same label the
// static tables use, so a filter by layer matches either kind.
func TestCustomCatalogEntryWithoutALayer(t *testing.T) {
	const code = "TEST_CATALOG_NO_LAYER"
	t.Cleanup(func() { UnregisterError(code) })

	require.NoError(t, RegisterError(CustomError{
		Code: code, Numeric: "60070", HTTPStatus: 400,
		Layer:   ErrorLayer(""),
		Message: UserMessage{En: "no layer"},
	}))

	var found *ErrorDefinition
	for _, def := range GetAllErrors() {
		if def.Code == code {
			d := def
			found = &d
		}
	}
	require.NotNil(t, found, "a registered code should appear in the catalog")
	require.NotEmpty(t, found.Layer)
	require.Equal(t, "no layer", found.Message)
}

func TestUnregisterErrorClearsEverything(t *testing.T) {
	const code = "TEST_UNREGISTER"
	require.NoError(t, RegisterError(CustomError{
		Code: code, Numeric: "60050", HTTPStatus: 404, Severity: SeverityLow,
		Message: UserMessage{En: "gone"},
	}))

	UnregisterError(code)

	require.False(t, IsRegistered(code))
	require.Equal(t, "9999", GetNumericCode(code))
	require.Equal(t, 0, GetHTTPStatus(code))
	require.NotEqual(t, "gone", GetUserMessage(code, "en"))
	_, ok := LookupError(code)
	require.False(t, ok)
}

func TestRegisteredErrorsAndCatalogIncludeCustomCodes(t *testing.T) {
	const code = "TEST_CATALOG"
	t.Cleanup(func() { UnregisterError(code) })

	require.NoError(t, RegisterError(CustomError{
		Code: code, Numeric: "60060", HTTPStatus: 418, Category: CategoryBusiness,
		Layer: LayerDomain, Message: UserMessage{En: "I am a teapot."},
	}))

	var found bool
	for _, def := range RegisteredErrors() {
		if def.Code == code {
			found = true
			require.Equal(t, "60060", def.Numeric)
		}
	}
	require.True(t, found, "RegisteredErrors must list the code")

	found = false
	for _, def := range GetAllErrors() {
		if def.Code == code {
			found = true
			require.Equal(t, "60060", def.NumericCode)
			require.Equal(t, 418, def.HTTPStatus)
			require.Equal(t, "I am a teapot.", def.Message)
			require.Equal(t, "Domain", def.Layer)
		}
	}
	require.True(t, found, "GetAllErrors must list the code")

	// The catalog must not list a code twice, now that it merges two sources.
	seen := make(map[string]bool)
	for _, def := range GetAllErrors() {
		require.False(t, seen[def.Code], "duplicate catalog entry for %s", def.Code)
		seen[def.Code] = true
	}
}

func TestRegistryStaysValidAfterCustomRegistration(t *testing.T) {
	const code = "TEST_VALIDATES"
	t.Cleanup(func() { UnregisterError(code) })

	require.NoError(t, RegisterError(CustomError{
		Code: code, Numeric: "60070", HTTPStatus: 422,
		Message: UserMessage{En: "en", Uz: "uz", Ru: "ru"},
	}))

	require.NoError(t, ValidateRegistryErr())
}

// TestRegistryConcurrentAccess is the reason the registry tables are guarded:
// run under -race it fails if registration and error construction share an
// unlocked map.
func TestRegistryConcurrentAccess(t *testing.T) {
	const code = "TEST_CONCURRENT"
	t.Cleanup(func() { UnregisterError(code) })

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = RegisterError(CustomError{
				Code: code, Numeric: "60080", HTTPStatus: 500,
				Message: UserMessage{En: "racing"},
			})
		}
	}()

	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = New(code, "read side")
			_ = GetSeverity(code)
			_ = GetLayer(code)
			_ = IsRetryable(code)
		}
	}()

	wg.Wait()
}
