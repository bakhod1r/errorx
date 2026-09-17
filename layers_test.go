package errorx

import (
	"errors"
	"testing"
)

func TestGetLayer_ApplicationAndInfrastructure(t *testing.T) {
	tests := []struct {
		code string
		want ErrorLayer
	}{
		{ErrAppUseCaseFailed, LayerApplication},
		{ErrAppNotFound, LayerApplication},
		{"APP_ANYTHING_UNREGISTERED", LayerApplication},
		{ErrInfraConnection, LayerInfrastructure},
		{ErrInfraRateLimited, LayerInfrastructure},
		{"INFRA_ANYTHING_UNREGISTERED", LayerInfrastructure},
		{ErrRepoNotFound, LayerRepository},
		{ErrDomainRule, LayerDomain},
	}
	for _, tt := range tests {
		if got := GetLayer(tt.code); got != tt.want {
			t.Errorf("GetLayer(%q) = %q, want %q", tt.code, got, tt.want)
		}
	}
}

func TestNewApplicationError(t *testing.T) {
	err := NewApplicationError(ErrAppPreconditionFailed, "")
	if err.Type != ErrAppPreconditionFailed {
		t.Fatalf("Type = %q, want %q", err.Type, ErrAppPreconditionFailed)
	}
	if err.Message != appMessages[ErrAppPreconditionFailed] {
		t.Fatalf("Message = %q, want the registered fallback", err.Message)
	}
	if err.HTTPStatus != 412 {
		t.Fatalf("HTTPStatus = %d, want 412", err.HTTPStatus)
	}
	if err.Code != CodeAppPreconditionFailed {
		t.Fatalf("Code = %q, want %q", err.Code, CodeAppPreconditionFailed)
	}
}

func TestNewInfraError(t *testing.T) {
	base := errors.New("dial tcp 127.0.0.1:5432: connect: connection refused")
	err := WrapInfraError(base, ErrInfraConnection, "")

	if !errors.Is(err, base) {
		t.Fatal("wrapped error should still match the original")
	}
	if err.HTTPStatus != 503 {
		t.Fatalf("HTTPStatus = %d, want 503", err.HTTPStatus)
	}
	if !GetRetryPolicy(ErrInfraConnection).Retryable {
		t.Fatal("a connection failure should be registered as retryable")
	}
}

func TestIsInfraError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"infra", NewInfraError(ErrInfraTimeout, ""), true},
		{"repo", NewRepoError(ErrRepoTimeout, ""), true},
		{"external", New(ErrExtTelegramTimeout, ""), true},
		{"domain", NewDomainError(ErrDomainRule, ""), false},
		{"application", NewApplicationError(ErrAppConflict, ""), false},
		{"plain", errors.New("boom"), false},
	}
	for _, tt := range tests {
		if got := IsInfraError(tt.err); got != tt.want {
			t.Errorf("%s: IsInfraError = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestMapInfraToServiceError(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{ErrInfraNotFound, ErrServiceNotFound},
		{ErrInfraConflict, ErrServiceAlreadyExists},
		{ErrInfraPermissionDenied, ErrServiceForbidden},
		{ErrInfraSerialization, ErrServiceValidation},
		{ErrInfraTimeout, ErrServiceDependency},
	}
	for _, tt := range tests {
		out := MapInfraToServiceError(NewInfraError(tt.in, ""))
		if out == nil {
			t.Fatalf("%s: expected a mapping", tt.in)
		}
		if out.Type != tt.want {
			t.Errorf("%s → %s, want %s", tt.in, out.Type, tt.want)
		}
	}

	if MapInfraToServiceError(NewDomainError(ErrDomainRule, "")) != nil {
		t.Fatal("a domain error is not an infrastructure error")
	}
}

func TestMapToApplicationError(t *testing.T) {
	t.Run("domain code is preserved", func(t *testing.T) {
		out := MapToApplicationError(NewDomainError(ErrDomainInvalidState, "already shipped"))
		if out.Type != ErrDomainInvalidState {
			t.Fatalf("Type = %q, want the domain code preserved", out.Type)
		}
	})

	t.Run("infrastructure code is translated", func(t *testing.T) {
		out := MapToApplicationError(NewInfraError(ErrInfraNotFound, ""))
		if out.Type != ErrAppNotFound {
			t.Fatalf("Type = %q, want %q", out.Type, ErrAppNotFound)
		}
	})

	t.Run("repo timeout becomes a dependency failure", func(t *testing.T) {
		out := MapToApplicationError(NewRepoError(ErrRepoTimeout, "statement timeout"))
		if out.Type != ErrAppDependencyFailed {
			t.Fatalf("Type = %q, want %q", out.Type, ErrAppDependencyFailed)
		}
	})

	t.Run("raw error becomes unknown", func(t *testing.T) {
		out := MapToApplicationError(errors.New("boom"))
		if out.Type != ErrAppUnknown {
			t.Fatalf("Type = %q, want %q", out.Type, ErrAppUnknown)
		}
	})

	if MapToApplicationError(nil) != nil {
		t.Fatal("nil in, nil out")
	}
}

// Infrastructure detail must not reach the client, no matter which entry point
// the transport layer uses.
func TestInfraCodeNeverLeaksToHandler(t *testing.T) {
	for _, in := range []*AppError{
		NewInfraError(ErrInfraConnection, "dial tcp: refused"),
		NewInfraError(ErrInfraNotFound, "no object at key"),
		NewInfraError(ErrInfraRateLimited, "throttled by s3"),
		NewRepoError(ErrRepoTimeout, "statement timeout"),
	} {
		out := MapServiceToHandlerError(MapToServiceError(in))

		if GetLayer(out.Type) != LayerHandler {
			t.Errorf("%s leaked as %q (layer %s), want a HANDLER_* code",
				in.Type, out.Type, GetLayer(out.Type))
		}
		if !errors.Is(out, in) {
			t.Errorf("%s: the original error should stay reachable for logs", in.Type)
		}
	}
}

func TestInfraCodeMapsToUsefulHandlerCode(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{ErrInfraNotFound, ErrHandlerNotFound},
		{ErrInfraConflict, ErrHandlerConflict},
		{ErrInfraConnection, ErrHandlerServiceUnavailable},
		{ErrInfraRateLimited, ErrHandlerTooManyRequests},
		{ErrInfraConfig, ErrHandlerInternal},
		{ErrRepoNotFound, ErrHandlerNotFound},
	}
	for _, tt := range tests {
		out := MapServiceToHandlerError(NewInfraError(tt.in, ""))
		if out.Type != tt.want {
			t.Errorf("%s → %s, want %s", tt.in, out.Type, tt.want)
		}
	}
}

// The application layer speaks to the client directly: its codes carry a
// registered status and user message, so they survive to the transport edge.
func TestApplicationCodeSurvivesToHandler(t *testing.T) {
	in := NewApplicationError(ErrAppForbidden, "user lacks the orders:write scope")

	out := MapServiceToHandlerError(MapToServiceError(in))
	if out.Type != ErrAppForbidden {
		t.Fatalf("Type = %q, want the application code preserved", out.Type)
	}
	if out.HTTPStatus != 403 {
		t.Fatalf("HTTPStatus = %d, want 403", out.HTTPStatus)
	}
}

// Full DDD round trip: infrastructure fails, the application layer renames it,
// the transport layer serves a generic code, and the driver error is still in
// the chain for the logs.
func TestFourLayerHandoff(t *testing.T) {
	driverErr := errors.New("write tcp 10.0.0.4:6379: broken pipe")

	infraErr := WrapInfraError(driverErr, ErrInfraConnection, "")
	appErr := MapToApplicationError(infraErr)
	handlerErr := MapServiceToHandlerError(appErr)

	if appErr.Type != ErrAppDependencyFailed {
		t.Fatalf("application layer: Type = %q, want %q", appErr.Type, ErrAppDependencyFailed)
	}
	if handlerErr.HTTPStatus != 503 {
		t.Fatalf("handler layer: HTTPStatus = %d, want 503", handlerErr.HTTPStatus)
	}
	if !errors.Is(handlerErr, driverErr) {
		t.Fatal("the driver error should still be reachable at the transport edge")
	}
	if got := GetUserMessage(handlerErr.Type, "en"); got == "" {
		t.Fatal("the client-facing code should have a user message")
	}
}
