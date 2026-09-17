package errorx

import (
	"errors"
)

// DomainError is implemented by domain-layer errors that carry a machine-readable
// code. Domain packages satisfy it without importing errorx, which keeps the
// dependency arrow pointing inward.
type DomainError interface {
	error
	Code() string
}

// ============================================================================
// Service Layer Error Codes
// ============================================================================

const (
	// Business logic errors
	ErrServiceInvalidInput  = "SERVICE_INVALID_INPUT"
	CodeServiceInvalidInput = "3001"

	ErrServiceValidation  = "SERVICE_VALIDATION_ERROR"
	CodeServiceValidation = "3002"

	ErrServiceNotFound  = "SERVICE_NOT_FOUND"
	CodeServiceNotFound = "3003"

	ErrServiceAlreadyExists  = "SERVICE_ALREADY_EXISTS"
	CodeServiceAlreadyExists = "3004"

	ErrServiceUnauthorized  = "SERVICE_UNAUTHORIZED"
	CodeServiceUnauthorized = "3005"

	ErrServiceForbidden  = "SERVICE_FORBIDDEN"
	CodeServiceForbidden = "3006"

	ErrServiceConflict  = "SERVICE_CONFLICT"
	CodeServiceConflict = "3007"

	ErrServiceBusinessRule  = "SERVICE_BUSINESS_RULE_VIOLATION"
	CodeServiceBusinessRule = "3008"

	ErrServiceDependency  = "SERVICE_DEPENDENCY_ERROR"
	CodeServiceDependency = "3009"

	// Authz specific errors
	ErrServiceRoleNotFound  = "SERVICE_ROLE_NOT_FOUND"
	CodeServiceRoleNotFound = "3010"

	ErrServicePermissionNotFound  = "SERVICE_PERMISSION_NOT_FOUND"
	CodeServicePermissionNotFound = "3011"

	ErrServicePolicyViolation  = "SERVICE_POLICY_VIOLATION"
	CodeServicePolicyViolation = "3012"

	ErrServiceScopeNotFound  = "SERVICE_SCOPE_NOT_FOUND"
	CodeServiceScopeNotFound = "3013"

	ErrServiceRelationNotFound  = "SERVICE_RELATION_NOT_FOUND"
	CodeServiceRelationNotFound = "3014"

	ErrServiceUnknown  = "SERVICE_UNKNOWN_ERROR"
	CodeServiceUnknown = "3099"
)

// Service error messages
var serviceMessages = map[string]string{
	ErrServiceInvalidInput:       "Invalid input provided",
	ErrServiceValidation:         "Validation failed",
	ErrServiceNotFound:           "Resource not found",
	ErrServiceAlreadyExists:      "Resource already exists",
	ErrServiceUnauthorized:       "Authentication required",
	ErrServiceForbidden:          "Permission denied",
	ErrServiceConflict:           "Resource conflict",
	ErrServiceBusinessRule:       "Business rule violation",
	ErrServiceDependency:         "Dependency service error",
	ErrServiceUnknown:            "Unknown service error",
	ErrServiceRoleNotFound:       "Role not found",
	ErrServicePermissionNotFound: "Permission not found",
	ErrServicePolicyViolation:    "Policy violation",
	ErrServiceScopeNotFound:      "Scope not found",
	ErrServiceRelationNotFound:   "Relation not found",
}

// NewServiceError creates a new service error
func NewServiceError(code, message string) *AppError {
	return New(code, message)
}

// WrapServiceError wraps an error as service error
func WrapServiceError(err error, code, message string) *AppError {
	return Wrap(err, code, message)
}

// MapDomainToServiceError converts a domain error to a service-layer AppError,
// and returns nil for anything that is not one. It accepts both an AppError
// carrying a domain-layer code (see [NewDomainError]) and any type implementing
// [DomainError].
//
// The original domain code is preserved as the Type so that handlers and
// clients can identify the exact business error (e.g. USER_INACTIVE).
func MapDomainToServiceError(err error) *AppError {
	// An AppError already built at the domain layer only needs to be recognized,
	// not rebuilt — it carries its own message, fields, and stack.
	var appErr *AppError
	if errors.As(err, &appErr) {
		if GetLayer(appErr.Type) != LayerDomain {
			return nil
		}
		return appErr
	}

	var domErr DomainError
	if !errors.As(err, &domErr) {
		return nil
	}

	code := domErr.Code()

	return &AppError{
		Type:       code,
		Code:       GetNumericCode(code),
		Message:    domErr.Error(),
		HTTPStatus: getHTTPStatus(code),
		UserMsg:    getUserMessage(code),
		Severity:   GetSeverity(code),
		Category:   GetCategory(code),
		Err:        err,
		Stack:      captureStack(),
	}
}

// MapToServiceError converts any error to a service-layer AppError. It accepts
// a domain error, an application error, a repository or infrastructure error,
// an external adapter error, or a raw error.
func MapToServiceError(err error) error {
	if err == nil {
		return nil
	}

	// 1. Domain error → preserve the business code; that is the useful part.
	if domAppErr := MapDomainToServiceError(err); domAppErr != nil {
		return domAppErr
	}

	// 2. Already an AppError — how it is treated depends on its layer.
	var appErr *AppError
	if errors.As(err, &appErr) {
		switch GetLayer(appErr.Type) {
		// Infrastructure detail stops here: translate it into the service
		// vocabulary so callers above never branch on a driver failure.
		case LayerRepository:
			return MapRepoToServiceError(err)

		case LayerInfrastructure:
			return MapInfraToServiceError(err)

		// Same layer or above, plus external codes that carry their own
		// registered status and message — pass through unchanged.
		case LayerService, LayerApplication, LayerHandler, LayerExternal:
			return err

		default:
			return err
		}
	}

	// 3. Raw error → unknown service error
	return WrapServiceError(err, ErrServiceUnknown, "")
}

// MapRepoToServiceError maps repository error to service error
func MapRepoToServiceError(err error, notFoundCode ...string) *AppError {
	if err == nil {
		return nil
	}

	// If it's already our AppError, check the code
	var appErr *AppError
	if errors.As(err, &appErr) {
		switch appErr.Type {
		case ErrRepoNotFound:
			code := ErrServiceNotFound
			msg := "Resource not found"
			if len(notFoundCode) > 0 {
				code = notFoundCode[0]
				if m, ok := serviceMessages[code]; ok {
					msg = m
				}
			}
			// Wrapped, not rebuilt: the repository error stays in the chain, so
			// errors.Is still finds it and a log of the service error still shows
			// what the driver actually said. Only Details — the client-facing
			// field — is carried across; the developer message stays behind.
			return WrapServiceError(err, code, msg).
				WithDetails(appErr.Details)
		case ErrRepoAlreadyExists:
			return WrapServiceError(err, ErrServiceAlreadyExists, "Resource already exists").
				WithDetails(appErr.Details)
		case ErrRepoConstraint:
			return WrapServiceError(err, ErrServiceConflict, "Resource conflict").
				WithDetails(appErr.Details)
		default:
			return WrapServiceError(err, ErrServiceDependency, "Repository error")
		}
	}

	// For non-AppError, wrap as unknown
	return WrapServiceError(err, ErrServiceUnknown, "Unknown error occurred")
}
