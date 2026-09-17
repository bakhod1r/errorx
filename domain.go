package errorx

import "errors"

// ============================================================================
// Domain Layer Error Codes
// ============================================================================

// Domain codes describe a violated business rule, not a failed mechanism: the
// entity refused the operation. They live in the 8xxx numeric range, leaving
// 6xxx free for the application-specific codes you register with
// [RegisterDomainCode].
const (
	// An aggregate would have been left in an illegal state.
	ErrDomainInvariant  = "DOMAIN_INVARIANT_VIOLATION"
	CodeDomainInvariant = "8001"

	// A business rule rejected an otherwise well-formed operation.
	ErrDomainRule  = "DOMAIN_RULE_VIOLATION"
	CodeDomainRule = "8002"

	// The operation is not legal from the entity's current state.
	ErrDomainInvalidState  = "DOMAIN_INVALID_STATE"
	CodeDomainInvalidState = "8003"

	// A value object rejected its input.
	ErrDomainInvalidValue  = "DOMAIN_INVALID_VALUE"
	CodeDomainInvalidValue = "8004"

	// The aggregate a command referred to does not exist.
	ErrDomainNotFound  = "DOMAIN_NOT_FOUND"
	CodeDomainNotFound = "8005"

	// Another aggregate already holds the identity or uniqueness claim.
	ErrDomainConflict  = "DOMAIN_CONFLICT"
	CodeDomainConflict = "8006"

	// Concurrent modification: the aggregate version moved underneath us.
	ErrDomainConcurrency  = "DOMAIN_CONCURRENCY_CONFLICT"
	CodeDomainConcurrency = "8007"

	ErrDomainUnknown  = "DOMAIN_UNKNOWN_ERROR"
	CodeDomainUnknown = "8099"
)

// Domain error messages
var domainMessages = map[string]string{
	ErrDomainInvariant:    "Domain invariant violated",
	ErrDomainRule:         "Business rule violated",
	ErrDomainInvalidState: "Operation not allowed in the current state",
	ErrDomainInvalidValue: "Invalid value",
	ErrDomainNotFound:     "Aggregate not found",
	ErrDomainConflict:     "Domain conflict",
	ErrDomainConcurrency:  "Concurrent modification detected",
	ErrDomainUnknown:      "Unknown domain error",
}

// NewDomainError creates a new domain error. Pass "" as message to use the
// registered message for the code.
func NewDomainError(code, message string) *AppError {
	if message == "" {
		message = domainMessages[code]
	}
	return New(code, message)
}

// WrapDomainError wraps an error as a domain error.
func WrapDomainError(err error, code, message string) *AppError {
	if message == "" {
		message = domainMessages[code]
	}
	return Wrap(err, code, message)
}

// IsDomainError reports whether err carries a domain-layer code — either one of
// the built-in DOMAIN_* codes, an application code registered with
// [LayerDomain], or a type implementing [DomainError].
func IsDomainError(err error) bool {
	if err == nil {
		return false
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		return GetLayer(appErr.Type) == LayerDomain
	}

	var domErr DomainError
	return errors.As(err, &domErr)
}

// registerDomainLayerCodes registers the built-in domain codes so the registry
// can answer for them like any other code.
func registerDomainLayerCodes() {
	codes := []domainCodeEntry{
		{ErrDomainInvariant, CodeDomainInvariant, 422, SeverityMedium, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceBusinessRule, LayerDomain,
			"The operation was rejected because it would leave data in an invalid state.",
			"Amal ma'lumotlarni noto'g'ri holatga olib kelgani uchun rad etildi.",
			"Операция отклонена, так как привела бы к недопустимому состоянию данных."},
		{ErrDomainRule, CodeDomainRule, 422, SeverityMedium, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceBusinessRule, LayerDomain,
			"The operation was rejected by a business rule.",
			"Amal biznes qoidasi tomonidan rad etildi.",
			"Операция отклонена бизнес-правилом."},
		{ErrDomainInvalidState, CodeDomainInvalidState, 409, SeverityMedium, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceConflict, LayerDomain,
			"The operation is not allowed in the current state.",
			"Bu amal joriy holatda ruxsat etilmagan.",
			"Операция недопустима в текущем состоянии."},
		{ErrDomainInvalidValue, CodeDomainInvalidValue, 400, SeverityLow, CategoryValidation,
			RetryPolicy{false, 0, 0}, ErrServiceValidation, LayerDomain,
			"The provided value is invalid.",
			"Kiritilgan qiymat noto'g'ri.",
			"Указанное значение недопустимо."},
		{ErrDomainNotFound, CodeDomainNotFound, 404, SeverityMedium, CategoryData,
			RetryPolicy{false, 0, 0}, ErrServiceNotFound, LayerDomain,
			"The requested record was not found.",
			"So'ralgan yozuv topilmadi.",
			"Запрашиваемая запись не найдена."},
		{ErrDomainConflict, CodeDomainConflict, 409, SeverityLow, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceAlreadyExists, LayerDomain,
			"The record conflicts with an existing one.",
			"Yozuv mavjud yozuv bilan ziddiyatli.",
			"Запись конфликтует с существующей."},
		{ErrDomainConcurrency, CodeDomainConcurrency, 409, SeverityMedium, CategoryBusiness,
			RetryPolicy{true, 1, 3}, ErrServiceConflict, LayerDomain,
			"The record was modified by someone else. Please retry.",
			"Yozuv boshqa foydalanuvchi tomonidan o'zgartirildi. Qayta urinib ko'ring.",
			"Запись была изменена другим пользователем. Повторите попытку."},
		{ErrDomainUnknown, CodeDomainUnknown, 500, SeverityHigh, CategoryBusiness,
			RetryPolicy{false, 0, 0}, ErrServiceUnknown, LayerDomain,
			"An unexpected error occurred.",
			"Kutilmagan xatolik yuz berdi.",
			"Произошла непредвиденная ошибка."},
	}

	for _, c := range codes {
		registerCode(c)
	}
}
