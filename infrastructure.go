package errorx

import "errors"

// ============================================================================
// Infrastructure Layer Error Codes
// ============================================================================

// Infrastructure codes describe a mechanism that failed — a connection, a
// timeout, a serialization step, a misconfiguration. They occupy 9100-9199.
//
// The REPO_* codes stay the specific vocabulary for persistence; INFRA_* covers
// everything else the infrastructure layer talks to, and is what the ./adapter
// packages fall back to for failures with no more precise code.
const (
	// A connection to a dependency could not be established.
	ErrInfraConnection  = "INFRA_CONNECTION_FAILED"
	CodeInfraConnection = "9101"

	// A dependency did not answer in time.
	ErrInfraTimeout  = "INFRA_TIMEOUT"
	CodeInfraTimeout = "9102"

	// A dependency is reachable but refusing work.
	ErrInfraUnavailable  = "INFRA_UNAVAILABLE"
	CodeInfraUnavailable = "9103"

	// The process is misconfigured: bad DSN, missing credentials, bad flag.
	ErrInfraConfig  = "INFRA_CONFIG_INVALID"
	CodeInfraConfig = "9104"

	// Encoding or decoding a payload failed.
	ErrInfraSerialization  = "INFRA_SERIALIZATION_FAILED"
	CodeInfraSerialization = "9105"

	// A read or write against a file, socket, or object store failed.
	ErrInfraIO  = "INFRA_IO_FAILED"
	CodeInfraIO = "9106"

	// The dependency rejected our credentials or scope.
	ErrInfraPermissionDenied  = "INFRA_PERMISSION_DENIED"
	CodeInfraPermissionDenied = "9107"

	// The requested object does not exist in the backing store.
	ErrInfraNotFound  = "INFRA_NOT_FOUND"
	CodeInfraNotFound = "9108"

	// The write collided with something already there.
	ErrInfraConflict  = "INFRA_CONFLICT"
	CodeInfraConflict = "9109"

	// The dependency throttled us.
	ErrInfraRateLimited  = "INFRA_RATE_LIMITED"
	CodeInfraRateLimited = "9110"

	ErrInfraUnknown  = "INFRA_UNKNOWN_ERROR"
	CodeInfraUnknown = "9199"
)

// Infrastructure error messages
var infraMessages = map[string]string{
	ErrInfraConnection:       "Connection to a dependency failed",
	ErrInfraTimeout:          "Dependency timed out",
	ErrInfraUnavailable:      "Dependency unavailable",
	ErrInfraConfig:           "Invalid infrastructure configuration",
	ErrInfraSerialization:    "Serialization failed",
	ErrInfraIO:               "I/O operation failed",
	ErrInfraPermissionDenied: "Permission denied by the dependency",
	ErrInfraNotFound:         "Object not found in the backing store",
	ErrInfraConflict:         "Write conflict in the backing store",
	ErrInfraRateLimited:      "Rate limited by the dependency",
	ErrInfraUnknown:          "Unknown infrastructure error",
}

// NewInfraError creates a new infrastructure-layer error. Pass "" as message to
// use the registered message for the code.
func NewInfraError(code, message string) *AppError {
	if message == "" {
		message = infraMessages[code]
	}
	return New(code, message)
}

// WrapInfraError wraps an error as an infrastructure-layer error.
func WrapInfraError(err error, code, message string) *AppError {
	if message == "" {
		message = infraMessages[code]
	}
	return Wrap(err, code, message)
}

// IsInfraError reports whether err came from the infrastructure layer —
// INFRA_*, REPO_*, or an EXT_* adapter code.
func IsInfraError(err error) bool {
	if err == nil {
		return false
	}

	var appErr *AppError
	if !errors.As(err, &appErr) {
		return false
	}

	switch GetLayer(appErr.Type) {
	case LayerInfrastructure, LayerRepository, LayerExternal:
		return true
	default:
		return false
	}
}

// MapInfraToServiceError translates an infrastructure failure into a
// service-layer error, so infrastructure detail stops at the boundary. It
// returns nil for errors that did not come from the infrastructure layer.
func MapInfraToServiceError(err error) *AppError {
	if !IsInfraError(err) {
		return nil
	}

	var appErr *AppError
	_ = errors.As(err, &appErr)

	code := ErrServiceDependency

	switch appErr.Type {
	case ErrInfraNotFound, ErrRepoNotFound:
		code = ErrServiceNotFound
	case ErrInfraConflict, ErrRepoAlreadyExists, ErrRepoConstraint:
		code = ErrServiceAlreadyExists
	case ErrInfraPermissionDenied:
		code = ErrServiceForbidden
	case ErrInfraSerialization:
		code = ErrServiceValidation
	}

	return WrapServiceError(err, code, "").WithDetails(appErr.Details)
}

// registerInfrastructureCodes registers the built-in infrastructure codes.
func registerInfrastructureCodes() {
	codes := []domainCodeEntry{
		{ErrInfraConnection, CodeInfraConnection, 503, SeverityCritical, CategoryNetwork,
			RetryPolicy{true, 10, 5}, ErrServiceDependency, LayerInfrastructure,
			"A required service is unavailable. Please try again later.",
			"Kerakli xizmat mavjud emas. Keyinroq urinib ko'ring.",
			"Необходимый сервис недоступен. Попробуйте позже."},
		{ErrInfraTimeout, CodeInfraTimeout, 504, SeverityHigh, CategoryNetwork,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerInfrastructure,
			"The operation timed out. Please try again.",
			"Amal vaqti tugadi. Qayta urinib ko'ring.",
			"Время ожидания операции истекло. Попробуйте снова."},
		{ErrInfraUnavailable, CodeInfraUnavailable, 503, SeverityHigh, CategorySystem,
			RetryPolicy{true, 15, 3}, ErrServiceDependency, LayerInfrastructure,
			"A required service is unavailable. Please try again later.",
			"Kerakli xizmat mavjud emas. Keyinroq urinib ko'ring.",
			"Необходимый сервис недоступен. Попробуйте позже."},
		{ErrInfraConfig, CodeInfraConfig, 500, SeverityCritical, CategorySystem,
			RetryPolicy{false, 0, 0}, ErrServiceUnknown, LayerInfrastructure,
			"A server-side configuration problem prevented the operation.",
			"Server sozlamalaridagi muammo amalga to'sqinlik qildi.",
			"Операция не выполнена из-за проблемы конфигурации сервера."},
		{ErrInfraSerialization, CodeInfraSerialization, 500, SeverityMedium, CategorySystem,
			RetryPolicy{false, 0, 0}, ErrServiceValidation, LayerInfrastructure,
			"The data could not be processed.",
			"Ma'lumotni qayta ishlab bo'lmadi.",
			"Не удалось обработать данные."},
		{ErrInfraIO, CodeInfraIO, 500, SeverityHigh, CategorySystem,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerInfrastructure,
			"A storage operation failed. Please try again.",
			"Saqlash amali bajarilmadi. Qayta urinib ko'ring.",
			"Операция хранения не выполнена. Попробуйте снова."},
		{ErrInfraPermissionDenied, CodeInfraPermissionDenied, 502, SeverityHigh, CategorySecurity,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerInfrastructure,
			"The operation was refused by a required service.",
			"Amal kerakli xizmat tomonidan rad etildi.",
			"Операция отклонена необходимым сервисом."},
		{ErrInfraNotFound, CodeInfraNotFound, 404, SeverityMedium, CategoryData,
			RetryPolicy{false, 0, 0}, ErrServiceNotFound, LayerInfrastructure,
			"The requested record was not found.",
			"So'ralgan yozuv topilmadi.",
			"Запрашиваемая запись не найдена."},
		{ErrInfraConflict, CodeInfraConflict, 409, SeverityMedium, CategoryData,
			RetryPolicy{false, 0, 0}, ErrServiceAlreadyExists, LayerInfrastructure,
			"The record conflicts with an existing one.",
			"Yozuv mavjud yozuv bilan ziddiyatli.",
			"Запись конфликтует с существующей."},
		{ErrInfraRateLimited, CodeInfraRateLimited, 429, SeverityMedium, CategoryExternal,
			RetryPolicy{true, 60, 3}, ErrServiceDependency, LayerInfrastructure,
			"Too many requests. Please try again later.",
			"So'rovlar juda ko'p. Keyinroq urinib ko'ring.",
			"Слишком много запросов. Попробуйте позже."},
		{ErrInfraUnknown, CodeInfraUnknown, 500, SeverityHigh, CategorySystem,
			RetryPolicy{false, 0, 0}, ErrServiceUnknown, LayerInfrastructure,
			"An unexpected error occurred.",
			"Kutilmagan xatolik yuz berdi.",
			"Произошла непредвиденная ошибка."},
	}

	for _, c := range codes {
		registerCode(c)
	}
}
