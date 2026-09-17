package errorx_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
)

// ============================================================================
// Validation
// ============================================================================

func TestValidationEmptyBuilderReturnsNil(t *testing.T) {
	v := errorx.NewValidation()
	if v.HasErrors() {
		t.Error("HasErrors() = true on an empty builder")
	}
	if err := v.Err(); err != nil {
		t.Errorf("Err() = %v, want nil so callers can use it as the guard", err)
	}
}

func TestValidationCollectsEveryField(t *testing.T) {
	err := errorx.NewValidation().
		Add("email", errorx.ErrValidation, "must be an email address").
		Add("age", errorx.ErrInvalidInput, "must be at least 18").
		Err()

	if err == nil {
		t.Fatal("Err() = nil, want an AppError")
	}
	if err.Type != errorx.ErrValidation {
		t.Errorf("Type = %q, want %q", err.Type, errorx.ErrValidation)
	}
	if err.HTTPStatus != 400 {
		t.Errorf("HTTPStatus = %d, want 400", err.HTTPStatus)
	}
	if len(err.Validation) != 2 {
		t.Fatalf("len(Validation) = %d, want 2", len(err.Validation))
	}
	if err.Validation[0].Field != "email" || err.Validation[1].Field != "age" {
		t.Errorf("fields = %v, want them in insertion order", err.Validation)
	}
	// The developer message should name the fields; that is the whole value of
	// it appearing in a log line.
	if !strings.Contains(err.Message, "email") || !strings.Contains(err.Message, "age") {
		t.Errorf("Message = %q, want it to name the failing fields", err.Message)
	}
}

func TestValidationResolvesMessageFromRegistry(t *testing.T) {
	err := errorx.NewValidation().Add("email", errorx.ErrValidation, "").Err()

	got := err.Validation[0].Message
	if got == "" {
		t.Fatal("empty message was not resolved from the registry")
	}
	if want := errorx.GetUserMessage(errorx.ErrValidation, ""); got != want {
		t.Errorf("message = %q, want the registry's %q", got, want)
	}
}

func TestValidationLangSelectsTranslation(t *testing.T) {
	err := errorx.NewValidation().
		WithLang("ru").
		Add("email", errorx.ErrValidation, "").
		Err()

	want := errorx.GetUserMessage(errorx.ErrValidation, "ru")
	if got := err.Validation[0].Message; got != want {
		t.Errorf("message = %q, want the Russian %q", got, want)
	}
}

func TestValidationAddErrReusesAppErrorCode(t *testing.T) {
	inner := errorx.New(errorx.ErrAlreadyExists, "duplicate email")
	err := errorx.NewValidation().AddErr("email", inner).Err()

	if got := err.Validation[0].Code; got != errorx.ErrAlreadyExists {
		t.Errorf("code = %q, want the inner error's %q", got, errorx.ErrAlreadyExists)
	}
	if got := err.Validation[0].Message; got != inner.UserMsg {
		t.Errorf("message = %q, want the inner error's user message %q", got, inner.UserMsg)
	}
}

// A plain error has no code and no message vetted for client consumption, so
// its text must not become the user-facing message.
func TestValidationAddErrDoesNotLeakPlainErrorText(t *testing.T) {
	secret := errors.New("pq: password authentication failed for user \"admin\"")
	err := errorx.NewValidation().AddErr("email", secret).Err()

	fe := err.Validation[0]
	if fe.Code != errorx.ErrValidation {
		t.Errorf("code = %q, want the generic %q", fe.Code, errorx.ErrValidation)
	}
	if strings.Contains(fe.Message, "password") {
		t.Errorf("message leaked the raw error text: %q", fe.Message)
	}
}

func TestValidationAddErrIgnoresNil(t *testing.T) {
	v := errorx.NewValidation().AddErr("email", nil)
	if v.HasErrors() {
		t.Error("a nil error was recorded as a failure")
	}
}

// Field failures must survive JSON encoding: naming the bad field is the point.
func TestValidationSerializesToJSON(t *testing.T) {
	err := errorx.NewValidation().Add("email", errorx.ErrValidation, "bad").Err()

	blob, marshalErr := json.Marshal(err)
	if marshalErr != nil {
		t.Fatalf("json.Marshal: %v", marshalErr)
	}
	if !strings.Contains(string(blob), `"validation"`) {
		t.Errorf("encoded error dropped the validation list: %s", blob)
	}
	// The internal fields must still be excluded.
	if strings.Contains(string(blob), `"Message"`) {
		t.Errorf("encoded error leaked the developer message: %s", blob)
	}
}

func TestValidationOmittedWhenEmpty(t *testing.T) {
	blob, err := json.Marshal(errorx.New(errorx.ErrNotFound, "nope"))
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(blob), "validation") {
		t.Errorf("non-validation error carries a validation key: %s", blob)
	}
}

func TestGetValidationErrorsLooksThroughWrapping(t *testing.T) {
	base := errorx.NewValidation().Add("email", errorx.ErrValidation, "bad").Err()
	wrapped := errorx.Wrap(base, errorx.ErrServiceValidation, "service rejected input")

	if got := errorx.GetValidationErrors(wrapped); len(got) != 1 {
		t.Fatalf("len = %d, want the wrapped error's 1 field failure", len(got))
	}
}

func TestGetValidationErrorsOnPlainError(t *testing.T) {
	if got := errorx.GetValidationErrors(errors.New("boom")); got != nil {
		t.Errorf("= %v, want nil", got)
	}
}

// ============================================================================
// Join
// ============================================================================

func TestJoinNoErrorsReturnsNil(t *testing.T) {
	if got := errorx.Join(); got != nil {
		t.Errorf("Join() = %v, want nil", got)
	}
	if got := errorx.Join(nil, nil); got != nil {
		t.Errorf("Join(nil, nil) = %v, want nil", got)
	}
}

// One failure is not an aggregate; wrapping it would make every caller unwrap
// for nothing.
func TestJoinSingleErrorPassesThrough(t *testing.T) {
	single := errorx.New(errorx.ErrNotFound, "nope")
	got := errorx.Join(nil, single, nil)

	if got != error(single) {
		t.Errorf("Join = %v, want the single error itself", got)
	}
}

func TestJoinDropsNils(t *testing.T) {
	a := errorx.New(errorx.ErrNotFound, "a")
	b := errorx.New(errorx.ErrTimeout, "b")

	var m *errorx.MultiError
	if !errors.As(errorx.Join(nil, a, nil, b, nil), &m) {
		t.Fatal("Join did not produce a MultiError")
	}
	if len(m.Errors) != 2 {
		t.Errorf("len(Errors) = %d, want 2", len(m.Errors))
	}
}

func TestJoinFlattensNestedAggregates(t *testing.T) {
	inner := errorx.Join(
		errorx.New(errorx.ErrNotFound, "a"),
		errorx.New(errorx.ErrTimeout, "b"),
	)
	outer := errorx.Join(inner, errorx.New(errorx.ErrConflict, "c"))

	var m *errorx.MultiError
	if !errors.As(outer, &m) {
		t.Fatal("Join did not produce a MultiError")
	}
	if len(m.Errors) != 3 {
		t.Errorf("len(Errors) = %d, want 3 — the nested aggregate was not flattened", len(m.Errors))
	}
}

// ============================================================================
// Dominant error selection
// ============================================================================

func TestJoinAdoptsHighestSeverity(t *testing.T) {
	low := errorx.New(errorx.ErrValidation, "low")            // SeverityLow
	critical := errorx.New(errorx.ErrRepoDatabase, "serious") // SeverityCritical

	joined := errorx.Join(low, critical)

	if got := errorx.GetCode(joined); got != errorx.ErrRepoDatabase {
		t.Errorf("GetCode = %q, want the critical %q", got, errorx.ErrRepoDatabase)
	}
}

// Order must not decide the outcome; severity must.
func TestJoinSeverityBeatsOrder(t *testing.T) {
	critical := errorx.New(errorx.ErrRepoDatabase, "serious")
	low := errorx.New(errorx.ErrValidation, "low")

	if got := errorx.GetCode(errorx.Join(critical, low)); got != errorx.ErrRepoDatabase {
		t.Errorf("critical first: GetCode = %q, want %q", got, errorx.ErrRepoDatabase)
	}
	if got := errorx.GetCode(errorx.Join(low, critical)); got != errorx.ErrRepoDatabase {
		t.Errorf("critical last: GetCode = %q, want %q", got, errorx.ErrRepoDatabase)
	}
}

func TestJoinTieBreaksOnHTTPStatus(t *testing.T) {
	// Both medium severity; 500 must win over 404.
	notFound := errorx.New(errorx.ErrNotFound, "missing")     // 404
	unknown := errorx.New(errorx.ErrServiceUnknown, "broken") // 500

	var m *errorx.MultiError
	if !errors.As(errorx.Join(notFound, unknown), &m) {
		t.Fatal("not a MultiError")
	}
	if m.HTTPStatus != 500 {
		t.Errorf("HTTPStatus = %d, want 500: the more serious status must win", m.HTTPStatus)
	}
}

func TestJoinPlainErrorsGetSyntheticDominant(t *testing.T) {
	joined := errorx.Join(errors.New("a"), errors.New("b"))

	if got := errorx.GetCode(joined); got != errorx.ErrInternal {
		t.Errorf("GetCode = %q, want the synthesized %q", got, errorx.ErrInternal)
	}
	var m *errorx.MultiError
	if !errors.As(joined, &m) {
		t.Fatal("not a MultiError")
	}
	if m.HTTPStatus == 0 {
		t.Error("synthesized dominant error has no HTTP status")
	}
}

// ============================================================================
// errors.Is / errors.As behavior
// ============================================================================

func TestJoinPreservesErrorsIsForEveryMember(t *testing.T) {
	sentinel := errors.New("driver sentinel")
	joined := errorx.Join(
		errorx.New(errorx.ErrNotFound, "a"),
		errorx.Wrap(sentinel, errorx.ErrTimeout, "b"),
	)

	if !errors.Is(joined, sentinel) {
		t.Error("errors.Is lost a sentinel held by a non-dominant member")
	}
}

// errors.As must resolve to the dominant error, not to whichever member came
// first — the response is built from the dominant one.
func TestAsResolvesToDominantNotFirst(t *testing.T) {
	first := errorx.New(errorx.ErrValidation, "low")
	dom := errorx.New(errorx.ErrRepoDatabase, "critical")

	var got *errorx.AppError
	if !errors.As(errorx.Join(first, dom), &got) {
		t.Fatal("errors.As found no AppError")
	}
	if got.Type != errorx.ErrRepoDatabase {
		t.Errorf("As resolved to %q, want the dominant %q", got.Type, errorx.ErrRepoDatabase)
	}
}

func TestIsAnswersForDominantOnly(t *testing.T) {
	joined := errorx.Join(
		errorx.New(errorx.ErrValidation, "low"),
		errorx.New(errorx.ErrRepoDatabase, "critical"),
	)

	if !errorx.Is(joined, errorx.ErrRepoDatabase) {
		t.Error("Is(dominant code) = false")
	}
	if errorx.Is(joined, errorx.ErrValidation) {
		t.Error("Is(non-dominant code) = true; use HasCode for the deep check")
	}
	if !errorx.HasCode(joined, errorx.ErrValidation) {
		t.Error("HasCode(non-dominant code) = false")
	}
}

func TestMultiErrorMessageNamesEveryMember(t *testing.T) {
	joined := errorx.Join(
		errorx.New(errorx.ErrNotFound, "first thing"),
		errorx.New(errorx.ErrTimeout, "second thing"),
	)

	msg := joined.Error()
	if !strings.Contains(msg, "first thing") || !strings.Contains(msg, "second thing") {
		t.Errorf("Error() = %q, want it to mention both failures", msg)
	}
}

// ============================================================================
// Inspection helpers
// ============================================================================

func TestAllCodesDeduplicates(t *testing.T) {
	joined := errorx.Join(
		errorx.New(errorx.ErrNotFound, "a"),
		errorx.New(errorx.ErrNotFound, "b"),
		errorx.New(errorx.ErrTimeout, "c"),
	)

	got := errorx.AllCodes(joined)
	if len(got) != 2 {
		t.Fatalf("AllCodes = %v, want 2 distinct codes", got)
	}
	if got[0] != errorx.ErrNotFound || got[1] != errorx.ErrTimeout {
		t.Errorf("AllCodes = %v, want them in first-seen order", got)
	}
}

func TestAllCodesOnSingleError(t *testing.T) {
	got := errorx.AllCodes(errorx.New(errorx.ErrNotFound, "a"))
	if len(got) != 1 || got[0] != errorx.ErrNotFound {
		t.Errorf("AllCodes = %v, want [%s]", got, errorx.ErrNotFound)
	}
}

func TestHasCodeOnNilAndPlainErrors(t *testing.T) {
	if errorx.HasCode(nil, errorx.ErrNotFound) {
		t.Error("HasCode(nil) = true")
	}
	if errorx.HasCode(errors.New("boom"), errorx.ErrNotFound) {
		t.Error("HasCode(plain error) = true")
	}
}

func TestSplitPartitionsByRetryability(t *testing.T) {
	joined := errorx.Join(
		errorx.New(errorx.ErrRepoTimeout, "retry me"),  // retryable
		errorx.New(errorx.ErrValidation, "never"),      // not retryable
		errorx.New(errorx.ErrRepoConnection, "retry2"), // retryable
	)

	retryable, fatal := errorx.Split(joined)
	if len(retryable) != 2 {
		t.Errorf("retryable = %d, want 2", len(retryable))
	}
	if len(fatal) != 1 {
		t.Errorf("fatal = %d, want 1", len(fatal))
	}
}

func TestFlattenCountsEveryMember(t *testing.T) {
	joined := errorx.Join(
		errorx.New(errorx.ErrNotFound, "a"),
		errorx.New(errorx.ErrTimeout, "b"),
		errors.New("not an AppError"),
	)

	if got := errorx.Flatten(joined); len(got) != 2 {
		t.Errorf("Flatten = %d AppErrors, want 2 (the plain error contributes none)", len(got))
	}
}

// An adapter that returns *AppError produces a typed nil inside a non-nil
// error interface whenever the underlying call succeeded. errors.As matches it,
// so anything that then reads a field panics.
func TestFlattenSurvivesTypedNilAppError(t *testing.T) {
	var typedNil *errorx.AppError
	var asError error = typedNil

	if got := errorx.Flatten(asError); len(got) != 0 {
		t.Errorf("Flatten = %v, want empty", got)
	}
	if errorx.HasCode(asError, errorx.ErrNotFound) {
		t.Error("HasCode(typed nil) = true")
	}
	if got := errorx.AllCodes(asError); len(got) != 0 {
		t.Errorf("AllCodes = %v, want empty", got)
	}
}

func TestFlattenNil(t *testing.T) {
	if got := errorx.Flatten(nil); got != nil {
		t.Errorf("Flatten(nil) = %v, want nil", got)
	}
}

// ============================================================================
// Retry semantics
// ============================================================================

// A batch is only safe to retry wholesale if nothing in it is permanent.
func TestMultiErrorRetryableOnlyWhenAllAre(t *testing.T) {
	allRetryable := errorx.Join(
		errorx.New(errorx.ErrRepoTimeout, "a"),
		errorx.New(errorx.ErrRepoConnection, "b"),
	)
	var m *errorx.MultiError
	if !errors.As(allRetryable, &m) {
		t.Fatal("not a MultiError")
	}
	if !m.IsRetryable() {
		t.Error("IsRetryable = false when every member is retryable")
	}

	mixed := errorx.Join(
		errorx.New(errorx.ErrRepoTimeout, "a"),
		errorx.New(errorx.ErrValidation, "b"),
	)
	if !errors.As(mixed, &m) {
		t.Fatal("not a MultiError")
	}
	if m.IsRetryable() {
		t.Error("IsRetryable = true despite a permanent member; retrying would just repeat it")
	}
}

func TestMultiErrorPlainMemberIsNotRetryable(t *testing.T) {
	joined := errorx.Join(
		errorx.New(errorx.ErrRepoTimeout, "a"),
		errors.New("unclassified"),
	)
	var m *errorx.MultiError
	if !errors.As(joined, &m) {
		t.Fatal("not a MultiError")
	}
	if m.IsRetryable() {
		t.Error("IsRetryable = true with an unclassified member; it may be permanent")
	}
}

// ============================================================================
// Registry-driven retry, the fix that makes adapter codes usable
// ============================================================================

// Codes registered with a retryable policy must report retryable. Before this,
// IsRetryable consulted only a hardcoded table, so every EXT_* adapter code
// silently answered false and RetryWithBackoff never retried it.
func TestIsRetryableHonorsRegisteredPolicy(t *testing.T) {
	cases := []struct {
		code string
		want bool
	}{
		{errorx.ErrExtFirebaseUnavailable, true},
		{errorx.ErrExtTelegramRateLimit, true},
		{errorx.ErrExtAsynqConnection, true},
		{errorx.ErrExtFirebaseInvalidToken, false},
		{errorx.ErrExtAsynqPayloadError, false},
		{errorx.ErrRepoSerialization, true},
		{errorx.ErrRepoUnavailable, true},
		{errorx.ErrRepoQuotaExceeded, false},
		{errorx.ErrRepoUnauthorized, false},
	}

	for _, c := range cases {
		if got := errorx.IsRetryable(c.code); got != c.want {
			t.Errorf("IsRetryable(%s) = %v, want %v", c.code, got, c.want)
		}
	}
}

func TestRetryableCodeHasAStrategy(t *testing.T) {
	// A code that says "retry me" but reports RetryNever contradicts itself.
	for _, code := range []string{errorx.ErrExtFirebaseUnavailable, errorx.ErrRepoSerialization} {
		if got := errorx.GetRetryStrategy(code); got == errorx.RetryNever {
			t.Errorf("GetRetryStrategy(%s) = %v, but IsRetryable says true", code, got)
		}
	}
}

func TestNewRepoCodesAreRegistered(t *testing.T) {
	cases := []struct {
		code       string
		wantStatus int
	}{
		{errorx.ErrRepoSerialization, 409},
		{errorx.ErrRepoUnavailable, 503},
		{errorx.ErrRepoReadOnly, 503},
		{errorx.ErrRepoQuotaExceeded, 507},
		{errorx.ErrRepoUnauthorized, 500},
	}

	for _, c := range cases {
		appErr := errorx.New(c.code, "test")
		if appErr.HTTPStatus != c.wantStatus {
			t.Errorf("%s: HTTPStatus = %d, want %d", c.code, appErr.HTTPStatus, c.wantStatus)
		}
		if appErr.Code == "" || appErr.Code == "9999" {
			t.Errorf("%s: numeric code = %q, want a registered one", c.code, appErr.Code)
		}
		if errorx.GetLayer(c.code) != errorx.LayerRepository {
			t.Errorf("%s: layer = %v, want %v", c.code, errorx.GetLayer(c.code), errorx.LayerRepository)
		}
	}
}

// A repository credential failure is our misconfiguration. Answering 401 would
// tell the caller to re-authenticate against something they never touched.
func TestRepoUnauthorizedIsNotClientFacing401(t *testing.T) {
	if got := errorx.New(errorx.ErrRepoUnauthorized, "").HTTPStatus; got == 401 {
		t.Errorf("HTTPStatus = 401; a storage credential failure is not the caller's fault")
	}
}
