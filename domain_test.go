package errorx

import (
	"errors"
	"fmt"
	"testing"
)

// testDomainErr is a domain type that satisfies DomainError without importing
// anything from errorx, the way a real domain package would.
type testDomainErr struct {
	code string
	msg  string
}

func (e *testDomainErr) Error() string { return fmt.Sprintf("%s: %s", e.code, e.msg) }
func (e *testDomainErr) Code() string  { return e.code }

func TestNewDomainError(t *testing.T) {
	err := NewDomainError(ErrDomainRule, "")
	if err.Type != ErrDomainRule {
		t.Fatalf("Type = %q, want %q", err.Type, ErrDomainRule)
	}
	if err.Message != domainMessages[ErrDomainRule] {
		t.Fatalf("empty message should fall back to the registered one, got %q", err.Message)
	}
	if err.Code != CodeDomainRule {
		t.Fatalf("Code = %q, want %q", err.Code, CodeDomainRule)
	}
	if err.HTTPStatus != 422 {
		t.Fatalf("HTTPStatus = %d, want 422", err.HTTPStatus)
	}

	custom := NewDomainError(ErrDomainRule, "order already shipped")
	if custom.Message != "order already shipped" {
		t.Fatalf("Message = %q, want the explicit message", custom.Message)
	}
}

func TestWrapDomainError(t *testing.T) {
	base := errors.New("age must be positive")
	err := WrapDomainError(base, ErrDomainInvalidValue, "")

	if !errors.Is(err, base) {
		t.Fatal("wrapped error should still match the original with errors.Is")
	}
	if err.Type != ErrDomainInvalidValue {
		t.Fatalf("Type = %q, want %q", err.Type, ErrDomainInvalidValue)
	}
}

func TestGetLayer_Domain(t *testing.T) {
	tests := []struct {
		code string
		want ErrorLayer
	}{
		{ErrDomainInvariant, LayerDomain},
		{ErrDomainConcurrency, LayerDomain},
		{"DOMAIN_ANYTHING_UNREGISTERED", LayerDomain},
		{ErrRepoNotFound, LayerRepository},
		{ErrServiceNotFound, LayerService},
		{ErrHandlerNotFound, LayerHandler},
		{ErrExtTelegramTimeout, LayerExternal},
		{"WHATEVER", LayerSystem},
	}
	for _, tt := range tests {
		if got := GetLayer(tt.code); got != tt.want {
			t.Errorf("GetLayer(%q) = %q, want %q", tt.code, got, tt.want)
		}
	}
}

func TestGetLayer_RegisteredCodeOverridesPrefix(t *testing.T) {
	// A business code without a DOMAIN_ prefix still reports the layer it was
	// registered with.
	RegisterDomainCode(DomainCode{
		Code: "TEST_ORDER_LOCKED", Numeric: "6900", HTTPStatus: 409,
		Severity: SeverityMedium, Category: CategoryBusiness,
		ServiceCode: ErrServiceConflict, Layer: LayerDomain,
		Message: UserMessage{En: "Order is locked."},
	})
	// The registry is process-global, so a code registered here stays visible
	// to every later test in the package unless it is removed.
	t.Cleanup(func() { UnregisterDomainCode("TEST_ORDER_LOCKED") })

	if got := GetLayer("TEST_ORDER_LOCKED"); got != LayerDomain {
		t.Fatalf("GetLayer = %q, want %q", got, LayerDomain)
	}
	if got := GetHTTPStatus("TEST_ORDER_LOCKED"); got != 409 {
		t.Fatalf("GetHTTPStatus = %d, want 409", got)
	}
	if got := GetDomainServiceCode("TEST_ORDER_LOCKED"); got != ErrServiceConflict {
		t.Fatalf("GetDomainServiceCode = %q, want %q", got, ErrServiceConflict)
	}
}

func TestIsDomainError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"domain AppError", NewDomainError(ErrDomainNotFound, ""), true},
		{"wrapped domain AppError", fmt.Errorf("load: %w", NewDomainError(ErrDomainRule, "")), true},
		{"repo AppError", NewRepoError(ErrRepoNotFound, "no row"), false},
		{"DomainError implementation", &testDomainErr{code: "USER_INACTIVE", msg: "inactive"}, true},
		{"plain error", errors.New("boom"), false},
	}
	for _, tt := range tests {
		if got := IsDomainError(tt.err); got != tt.want {
			t.Errorf("%s: IsDomainError = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestMapDomainToServiceError_AppError(t *testing.T) {
	in := NewDomainError(ErrDomainInvalidState, "cannot ship a cancelled order")

	out := MapDomainToServiceError(in)
	if out == nil {
		t.Fatal("domain AppError should be recognized")
	}
	if out.Type != ErrDomainInvalidState {
		t.Fatalf("Type = %q, want the domain code preserved", out.Type)
	}
	if out.Message != "cannot ship a cancelled order" {
		t.Fatalf("Message = %q, want the original message kept", out.Message)
	}

	if MapDomainToServiceError(NewRepoError(ErrRepoTimeout, "")) != nil {
		t.Fatal("a repo error is not a domain error")
	}
}

func TestMapDomainToServiceError_Interface(t *testing.T) {
	out := MapDomainToServiceError(&testDomainErr{code: ErrDomainConflict, msg: "duplicate"})
	if out == nil {
		t.Fatal("DomainError implementation should be mapped")
	}
	if out.Type != ErrDomainConflict {
		t.Fatalf("Type = %q, want %q", out.Type, ErrDomainConflict)
	}
	if out.HTTPStatus != 409 {
		t.Fatalf("HTTPStatus = %d, want 409 from the registry", out.HTTPStatus)
	}
}

// The point of the layer wrappers: an error raised in the domain survives the
// trip out to the transport boundary with its code and status intact.
func TestDomainErrorSurvivesLayerHandoff(t *testing.T) {
	domainErr := NewDomainError(ErrDomainConcurrency, "version mismatch")

	serviceErr := MapToServiceError(domainErr)
	handlerErr := MapServiceToHandlerError(serviceErr)

	if handlerErr.Type != ErrDomainConcurrency {
		t.Fatalf("Type = %q, want the domain code to survive", handlerErr.Type)
	}
	if handlerErr.HTTPStatus != 409 {
		t.Fatalf("HTTPStatus = %d, want 409", handlerErr.HTTPStatus)
	}
	if !errors.Is(handlerErr, domainErr) {
		t.Fatal("the original domain error should still be reachable with errors.Is")
	}
	if policy := GetRetryPolicy(ErrDomainConcurrency); !policy.Retryable {
		t.Fatal("a concurrency conflict should be registered as retryable")
	}
}
