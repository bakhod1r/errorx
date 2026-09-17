package errorx

import "errors"

// ============================================================================
// Application Layer Error Codes
// ============================================================================

// Application codes describe a use case that could not be carried out: the
// command was malformed, a precondition did not hold, or an orchestration step
// failed. They occupy 9000-9099.
//
// In a three-layer clean architecture these are interchangeable with the
// SERVICE_* codes; APP_* exists so DDD codebases can name the layer the way
// they name it in the code.
const (
	// The use case failed for a reason none of the other codes describe.
	ErrAppUseCaseFailed  = "APP_USE_CASE_FAILED"
	CodeAppUseCaseFailed = "9001"

	// The incoming command or query is malformed.
	ErrAppInvalidCommand  = "APP_INVALID_COMMAND"
	CodeAppInvalidCommand = "9002"

	// A precondition of the use case did not hold.
	ErrAppPreconditionFailed  = "APP_PRECONDITION_FAILED"
	CodeAppPreconditionFailed = "9003"

	// The caller is not authenticated.
	ErrAppUnauthorized  = "APP_UNAUTHORIZED"
	CodeAppUnauthorized = "9004"

	// The caller is authenticated but not allowed to run this use case.
	ErrAppForbidden  = "APP_FORBIDDEN"
	CodeAppForbidden = "9005"

	// The aggregate the use case operates on does not exist.
	ErrAppNotFound  = "APP_NOT_FOUND"
	CodeAppNotFound = "9006"

	// The use case conflicts with the current state of the system.
	ErrAppConflict  = "APP_CONFLICT"
	CodeAppConflict = "9007"

	// The unit of work could not be committed.
	ErrAppTransactionFailed  = "APP_TRANSACTION_FAILED"
	CodeAppTransactionFailed = "9008"

	// A collaborator the use case orchestrates failed.
	ErrAppDependencyFailed  = "APP_DEPENDENCY_FAILED"
	CodeAppDependencyFailed = "9009"

	ErrAppUnknown  = "APP_UNKNOWN_ERROR"
	CodeAppUnknown = "9099"
)

// Application error messages
var appMessages = map[string]string{
	ErrAppUseCaseFailed:      "Use case failed",
	ErrAppInvalidCommand:     "Invalid command",
	ErrAppPreconditionFailed: "Precondition failed",
	ErrAppUnauthorized:       "Unauthorized",
	ErrAppForbidden:          "Forbidden",
	ErrAppNotFound:           "Not found",
	ErrAppConflict:           "Conflict with the current state",
	ErrAppTransactionFailed:  "Transaction failed",
	ErrAppDependencyFailed:   "A dependency failed",
	ErrAppUnknown:            "Unknown application error",
}

// NewApplicationError creates a new application-layer error. Pass "" as message
// to use the registered message for the code.
func NewApplicationError(code, message string) *AppError {
	if message == "" {
		message = appMessages[code]
	}
	return New(code, message)
}

// WrapApplicationError wraps an error as an application-layer error.
func WrapApplicationError(err error, code, message string) *AppError {
	if message == "" {
		message = appMessages[code]
	}
	return Wrap(err, code, message)
}

// MapToApplicationError converts any error into an application-layer AppError.
//
// Domain errors keep their own code, because the business meaning is what the
// caller needs. Infrastructure and repository errors are translated, because
// "the database timed out" is not something a use case caller can act on.
func MapToApplicationError(err error) *AppError {
	if err == nil {
		return nil
	}

	// A domain error is the answer, not a failure to translate.
	if domErr := MapDomainToServiceError(err); domErr != nil {
		return domErr
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		switch GetLayer(appErr.Type) {
		case LayerApplication:
			return appErr

		case LayerInfrastructure, LayerRepository, LayerExternal:
			return mapInfraCodeToApplication(appErr)

		case LayerService:
			// Three-layer vocabulary: SERVICE_* already means this layer.
			return appErr

		default:
			return WrapApplicationError(err, ErrAppUnknown, "")
		}
	}

	return WrapApplicationError(err, ErrAppUnknown, "")
}

// mapInfraCodeToApplication translates a lower-layer failure into the use-case
// vocabulary, keeping the original error reachable through Unwrap.
func mapInfraCodeToApplication(appErr *AppError) *AppError {
	code := ErrAppDependencyFailed

	switch appErr.Type {
	case ErrRepoNotFound, ErrInfraNotFound:
		code = ErrAppNotFound
	case ErrRepoAlreadyExists, ErrRepoConstraint, ErrInfraConflict:
		code = ErrAppConflict
	case ErrRepoTransaction:
		code = ErrAppTransactionFailed
	case ErrInfraSerialization:
		code = ErrAppInvalidCommand
	case ErrInfraPermissionDenied:
		code = ErrAppForbidden
	}

	return WrapApplicationError(appErr, code, "").WithDetails(appErr.Details)
}

// registerApplicationCodes registers the built-in application codes.
func registerApplicationCodes() {
	codes := []domainCodeEntry{
		{ErrAppUseCaseFailed, CodeAppUseCaseFailed, 500, SeverityHigh, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceUnknown, LayerApplication,
			"The operation could not be completed.",
			"Amalni bajarib bo'lmadi.",
			"Не удалось выполнить операцию."},
		{ErrAppInvalidCommand, CodeAppInvalidCommand, 400, SeverityLow, CategoryValidation,
			RetryPolicy{false, 0, 0}, ErrServiceInvalidInput, LayerApplication,
			"The request is invalid.",
			"So'rov noto'g'ri.",
			"Запрос недействителен."},
		{ErrAppPreconditionFailed, CodeAppPreconditionFailed, 412, SeverityMedium, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceBusinessRule, LayerApplication,
			"A precondition for this operation was not met.",
			"Bu amal uchun shart bajarilmadi.",
			"Не выполнено условие для этой операции."},
		{ErrAppUnauthorized, CodeAppUnauthorized, 401, SeverityMedium, CategorySecurity,
			RetryPolicy{false, 0, 0}, ErrServiceUnauthorized, LayerApplication,
			"Authentication is required.",
			"Autentifikatsiya talab qilinadi.",
			"Требуется аутентификация."},
		{ErrAppForbidden, CodeAppForbidden, 403, SeverityMedium, CategorySecurity,
			RetryPolicy{false, 0, 0}, ErrServiceForbidden, LayerApplication,
			"You do not have permission to perform this operation.",
			"Bu amalni bajarishga ruxsatingiz yo'q.",
			"У вас нет прав на выполнение этой операции."},
		{ErrAppNotFound, CodeAppNotFound, 404, SeverityMedium, CategoryData,
			RetryPolicy{false, 0, 0}, ErrServiceNotFound, LayerApplication,
			"The requested record was not found.",
			"So'ralgan yozuv topilmadi.",
			"Запрашиваемая запись не найдена."},
		{ErrAppConflict, CodeAppConflict, 409, SeverityLow, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceConflict, LayerApplication,
			"The operation conflicts with the current state.",
			"Amal joriy holat bilan ziddiyatli.",
			"Операция конфликтует с текущим состоянием."},
		{ErrAppTransactionFailed, CodeAppTransactionFailed, 500, SeverityHigh, CategorySystem,
			RetryPolicy{true, 5, 2}, ErrServiceDependency, LayerApplication,
			"The operation could not be saved. Please try again.",
			"Amalni saqlab bo'lmadi. Qayta urinib ko'ring.",
			"Не удалось сохранить операцию. Попробуйте снова."},
		{ErrAppDependencyFailed, CodeAppDependencyFailed, 503, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 10, 3}, ErrServiceDependency, LayerApplication,
			"A required service is unavailable. Please try again later.",
			"Kerakli xizmat mavjud emas. Keyinroq urinib ko'ring.",
			"Необходимый сервис недоступен. Попробуйте позже."},
		{ErrAppUnknown, CodeAppUnknown, 500, SeverityHigh, CategorySystem,
			RetryPolicy{false, 0, 0}, ErrServiceUnknown, LayerApplication,
			"An unexpected error occurred.",
			"Kutilmagan xatolik yuz berdi.",
			"Произошла непредвиденная ошибка."},
	}

	for _, c := range codes {
		registerCode(c)
	}
}
