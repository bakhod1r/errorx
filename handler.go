package errorx

import (
	"errors"
)

// ============================================================================
// Handler Layer Error Codes
// ============================================================================

const (
	// HTTP handler errors
	ErrHandlerBadRequest  = "HANDLER_BAD_REQUEST"
	CodeHandlerBadRequest = "4000"

	ErrHandlerUnauthorized  = "HANDLER_UNAUTHORIZED"
	CodeHandlerUnauthorized = "4001"

	ErrHandlerForbidden  = "HANDLER_FORBIDDEN"
	CodeHandlerForbidden = "4003"

	ErrHandlerNotFound  = "HANDLER_NOT_FOUND"
	CodeHandlerNotFound = "4004"

	ErrHandlerMethodNotAllowed  = "HANDLER_METHOD_NOT_ALLOWED"
	CodeHandlerMethodNotAllowed = "4005"

	ErrHandlerConflict  = "HANDLER_CONFLICT"
	CodeHandlerConflict = "4009"

	ErrHandlerTooManyRequests  = "HANDLER_TOO_MANY_REQUESTS"
	CodeHandlerTooManyRequests = "4029"

	ErrHandlerNotImplemented  = "HANDLER_NOT_IMPLEMENTED"
	CodeHandlerNotImplemented = "5001"

	ErrHandlerServiceUnavailable  = "HANDLER_SERVICE_UNAVAILABLE"
	CodeHandlerServiceUnavailable = "5003"

	ErrHandlerInternal  = "HANDLER_INTERNAL_ERROR"
	CodeHandlerInternal = "5000"

	ErrHandlerUnknown  = "HANDLER_UNKNOWN_ERROR"
	CodeHandlerUnknown = "5099"
)

// Handler error messages
var handlerMessages = map[string]string{
	ErrHandlerBadRequest:         "Bad request",
	ErrHandlerUnauthorized:       "Unauthorized access",
	ErrHandlerForbidden:          "Forbidden access",
	ErrHandlerNotFound:           "Resource not found",
	ErrHandlerMethodNotAllowed:   "Method not allowed",
	ErrHandlerConflict:           "Resource conflict",
	ErrHandlerTooManyRequests:    "Too many requests",
	ErrHandlerNotImplemented:     "Not implemented",
	ErrHandlerServiceUnavailable: "Service unavailable",
	ErrHandlerInternal:           "Internal server error",
	ErrHandlerUnknown:            "Unknown error",
}

// NewHandlerError creates a new handler error
func NewHandlerError(code, message string) *AppError {
	return New(code, message)
}

// WrapHandlerError wraps an error as handler error
func WrapHandlerError(err error, code, message string) *AppError {
	return Wrap(err, code, message)
}

// MapServiceToHandlerError maps service error to handler error.
// Domain codes (6xxx) and external codes (7xxx) are preserved as-is
// so that clients receive the specific error code. Repo/service codes
// are translated to generic handler codes to hide infrastructure details.
//
// Only Details crosses the boundary, never Message: Message is the developer
// message and may name a table, a host, or a driver failure, and Details is the
// field documented as client-facing. The original error stays reachable through
// Unwrap, so a log of the returned error still shows the full chain.
//
// The returned error is always a new one. Mapping never mutates the error it
// was given, because a caller may hold it, log it, or map it again from another
// goroutine.
func MapServiceToHandlerError(err error) *AppError {
	if err == nil {
		return nil
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		// Infrastructure detail never reaches a client: "the connection pool is
		// exhausted" is not an answer to an HTTP request. Translate it first,
		// before the registered-status shortcut below can pass it through.
		if layer := GetLayer(appErr.Type); layer == LayerInfrastructure || layer == LayerRepository {
			return mapInfraCodeToHandler(appErr)
		}

		// Domain, application, and external codes carry a registered HTTP status
		// and a user-facing message — preserve them so the client sees the
		// specific code.
		if status := GetHTTPStatus(appErr.Type); status != 0 {
			if appErr.HTTPStatus == status {
				return appErr
			}
			// The registry disagrees with the status the error carries, so the
			// error has to change — and the caller still holds the original, so
			// what changes is a copy of it.
			mapped := appErr.clone()
			mapped.HTTPStatus = status
			return mapped
		}

		// Service codes → handler codes (hide infra details)
		switch appErr.Type {
		case ErrServiceNotFound, ErrServiceRoleNotFound,
			ErrServicePermissionNotFound, ErrServiceScopeNotFound,
			ErrServiceRelationNotFound:
			return WrapHandlerError(err, ErrHandlerNotFound, "").
				WithDetails(appErr.Details)

		case ErrServiceInvalidInput, ErrServiceValidation:
			return WrapHandlerError(err, ErrHandlerBadRequest, "").
				WithDetails(appErr.Details)

		case ErrServiceUnauthorized:
			return WrapHandlerError(err, ErrHandlerUnauthorized, "").
				WithDetails(appErr.Details)

		case ErrServiceForbidden, ErrServicePolicyViolation:
			return WrapHandlerError(err, ErrHandlerForbidden, "").
				WithDetails(appErr.Details)

		case ErrServiceConflict, ErrServiceAlreadyExists:
			return WrapHandlerError(err, ErrHandlerConflict, "").
				WithDetails(appErr.Details)

		case ErrServiceBusinessRule:
			return WrapHandlerError(err, ErrHandlerBadRequest, "").
				WithDetails(appErr.Details)

		case ErrServiceDependency:
			return WrapHandlerError(err, ErrHandlerServiceUnavailable, "").
				WithDetails(appErr.Details)

		default:
			return WrapHandlerError(err, ErrHandlerInternal, "")
		}
	}

	return WrapHandlerError(err, ErrHandlerInternal, "")
}

// mapInfraCodeToHandler turns an infrastructure or repository failure into a
// generic handler code. The original error stays reachable through Unwrap, so
// logs keep the detail the client does not get.
func mapInfraCodeToHandler(appErr *AppError) *AppError {
	code := ErrHandlerInternal

	switch appErr.Type {
	case ErrRepoNotFound, ErrInfraNotFound:
		code = ErrHandlerNotFound
	case ErrRepoAlreadyExists, ErrRepoConstraint, ErrInfraConflict:
		code = ErrHandlerConflict
	case ErrRepoTimeout, ErrRepoConnection, ErrInfraConnection,
		ErrInfraTimeout, ErrInfraUnavailable, ErrInfraIO:
		code = ErrHandlerServiceUnavailable
	case ErrInfraRateLimited:
		code = ErrHandlerTooManyRequests
	}

	return WrapHandlerError(appErr, code, "").WithDetails(appErr.Details)
}

// MapToHTTPStatus maps error code to HTTP status code
func MapToHTTPStatus(code string) int {
	switch code {
	// 400 errors
	case ErrHandlerBadRequest, ErrServiceInvalidInput, ErrServiceValidation:
		return 400

	// 401 errors
	case ErrHandlerUnauthorized, ErrServiceUnauthorized:
		return 401

	// 403 errors
	case ErrHandlerForbidden, ErrServiceForbidden:
		return 403

	// 404 errors
	case ErrHandlerNotFound, ErrServiceNotFound, ErrRepoNotFound:
		return 404

	// 405 errors
	case ErrHandlerMethodNotAllowed:
		return 405

	// 409 errors
	case ErrHandlerConflict, ErrServiceConflict, ErrServiceAlreadyExists, ErrRepoAlreadyExists:
		return 409

	// 429 errors
	case ErrHandlerTooManyRequests:
		return 429

	// 500 errors
	case ErrHandlerInternal, ErrServiceUnknown, ErrRepoDatabase, ErrRepoUnknown:
		return 500

	// 501 errors
	case ErrHandlerNotImplemented:
		return 501

	// 503 errors
	case ErrHandlerServiceUnavailable:
		return 503

	// 504 errors
	case ErrRepoTimeout:
		return 504

	default:
		return 500
	}
}
