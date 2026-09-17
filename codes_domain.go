package errorx

import "sync"

// RetryPolicy defines retry behavior for an error code.
type RetryPolicy struct {
	Retryable  bool
	RetryAfter int // seconds
	MaxRetries int
}

// domainCodeEntry holds all metadata for a single error code.
type domainCodeEntry struct {
	code        string
	numeric     string
	httpStatus  int
	severity    ErrorSeverity
	category    ErrorCategory
	retry       RetryPolicy
	serviceCode string // which service error code this maps to
	layer       ErrorLayer
	en, uz, ru  string
}

// DomainCode describes one application error code and everything the registry
// needs to know about it. Applications own their business codes; errorx ships
// only the infrastructure ones (repo, service, handler, and the ./adapter
// external-service codes).
type DomainCode struct {
	// Code is the stable string identifier, e.g. "USER_NOT_FOUND".
	Code string
	// Numeric is the machine-facing numeric code returned to clients.
	Numeric string
	// HTTPStatus is the status the transport layer should respond with.
	HTTPStatus int
	Severity   ErrorSeverity
	Category   ErrorCategory
	Retry      RetryPolicy
	// ServiceCode is the service-layer code this maps to, e.g. ErrServiceNotFound.
	ServiceCode string
	// Layer is the layer the code belongs to. Leave it empty and GetLayer falls
	// back to the code prefix; business codes usually want LayerDomain.
	Layer ErrorLayer
	// Message is the user-facing text, per language.
	Message UserMessage
}

// RegisterDomainCode adds a code to the registry, overwriting any previous
// registration of the same code. Call it during application startup, before
// any goroutine reads the registry.
func RegisterDomainCode(c DomainCode) {
	registerCode(domainCodeEntry{
		code:        c.Code,
		numeric:     c.Numeric,
		httpStatus:  c.HTTPStatus,
		severity:    c.Severity,
		category:    c.Category,
		retry:       c.Retry,
		serviceCode: c.ServiceCode,
		layer:       c.Layer,
		en:          c.Message.En,
		uz:          c.Message.Uz,
		ru:          c.Message.Ru,
	})
}

// RegisterDomainCodes registers a batch of codes in order.
func RegisterDomainCodes(codes ...DomainCode) {
	for _, c := range codes {
		RegisterDomainCode(c)
	}
}

// UnregisterDomainCode removes a code from the registry completely: its
// numeric code, severity, category, retry policy, service mapping, and layer,
// plus the message and HTTP status that [RemoveError] handles.
//
// [RemoveError] alone is not enough — it clears only the message and status, so
// the code keeps answering [GetNumericCode], [GetSeverity], and the rest, and a
// test that registers a code leaks it into every later test in the package.
func UnregisterDomainCode(code string) {
	regMu.Lock()
	delete(domainNumericCodes, code)
	delete(domainSeverities, code)
	delete(domainCategories, code)
	delete(domainRetryPolicies, code)
	delete(domainToServiceCode, code)
	delete(domainLayers, code)
	regMu.Unlock()
	RemoveError(code)
}

// regMu guards the registry tables below. Registration is documented as a
// startup activity, but "documented" is not "enforced": an application that
// registers a code from a plugin, a config reload, or a test running in
// parallel would otherwise race every error construction, since New reads these
// tables on every call.
var regMu sync.RWMutex

var (
	domainNumericCodes  = make(map[string]string)
	domainSeverities    = make(map[string]ErrorSeverity)
	domainCategories    = make(map[string]ErrorCategory)
	domainRetryPolicies = make(map[string]RetryPolicy)
	domainToServiceCode = make(map[string]string)
	domainLayers        = make(map[string]ErrorLayer)
)

func lookupNumericCode(code string) (string, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	v, ok := domainNumericCodes[code]
	return v, ok
}

func lookupSeverity(code string) (ErrorSeverity, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	v, ok := domainSeverities[code]
	return v, ok
}

func lookupCategory(code string) (ErrorCategory, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	v, ok := domainCategories[code]
	return v, ok
}

func lookupLayer(code string) (ErrorLayer, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	v, ok := domainLayers[code]
	return v, ok
}

func lookupRetryPolicy(code string) (RetryPolicy, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	v, ok := domainRetryPolicies[code]
	return v, ok
}

func lookupServiceCode(code string) (string, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	v, ok := domainToServiceCode[code]
	return v, ok
}

// registeredNumericCodes returns a copy of the code-to-numeric table, so a
// caller can iterate it without holding the lock.
func registeredNumericCodes() map[string]string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make(map[string]string, len(domainNumericCodes))
	for code, numeric := range domainNumericCodes {
		out[code] = numeric
	}
	return out
}

func init() {
	registerDomainLayerCodes()
	registerApplicationCodes()
	registerInfrastructureCodes()
	registerExternalCodes()
	registerBrokerCodes()
	registerRepoCodes()
	registerRepoRetryPolicies()
}

// registerRepoCodes registers the repository codes that the storage adapters
// need but that predate the registry: the older REPO_* constants in
// repository.go are answered by the hardcoded tables in types.go and
// registry.go, while these carry their own metadata.
func registerRepoCodes() {
	codes := []domainCodeEntry{
		// ================================================================
		// Repository, registry-backed (2008-2012)
		// ================================================================
		{ErrRepoSerialization, CodeRepoSerialization, 409, SeverityLow, CategoryData,
			RetryPolicy{true, 1, 3}, ErrServiceConflict, LayerRepository,
			"The record was changed concurrently. Please try again.",
			"Yozuv bir vaqtda o'zgartirildi. Qayta urinib ko'ring.",
			"Запись была изменена одновременно. Попробуйте снова."},
		{ErrRepoUnavailable, CodeRepoUnavailable, 503, SeverityCritical, CategorySystem,
			RetryPolicy{true, 10, 5}, ErrServiceDependency, LayerRepository,
			"Storage is temporarily unavailable.",
			"Ma'lumotlar ombori vaqtincha mavjud emas.",
			"Хранилище временно недоступно."},
		{ErrRepoReadOnly, CodeRepoReadOnly, 503, SeverityCritical, CategorySystem,
			RetryPolicy{true, 15, 3}, ErrServiceDependency, LayerRepository,
			"Storage is not accepting writes right now.",
			"Ma'lumotlar ombori hozir yozishni qabul qilmayapti.",
			"Хранилище сейчас не принимает запись."},
		{ErrRepoQuotaExceeded, CodeRepoQuotaExceeded, 507, SeverityCritical, CategorySystem,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerRepository,
			"Storage capacity exceeded.",
			"Ma'lumotlar ombori sig'imi tugadi.",
			"Превышена емкость хранилища."},
		{ErrRepoUnauthorized, CodeRepoUnauthorized, 500, SeverityCritical, CategorySystem,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerRepository,
			"Storage authentication failed.",
			"Ma'lumotlar omboriga kirishda autentifikatsiya xatosi.",
			"Ошибка аутентификации хранилища."},
	}

	for _, c := range codes {
		registerCode(c)
	}
}

//nolint:funlen // static data table: external service error codes
func registerExternalCodes() {
	codes := []domainCodeEntry{
		// ================================================================
		// Firebase FCM (7001-7010)
		// ================================================================
		{ErrExtFirebaseSendFailed, CodeExtFirebaseSendFailed, 502, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 15, 3}, ErrServiceDependency, LayerExternal,
			"Notification sending failed.",
			"Bildirishnoma yuborishda xatolik.",
			"Ошибка отправки уведомления."},
		{ErrExtFirebaseInvalidToken, CodeExtFirebaseInvalidToken, 400, SeverityLow, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceValidation, LayerExternal,
			"Invalid device token.",
			"Qurilma tokeni noto'g'ri.",
			"Недействительный токен устройства."},
		{ErrExtFirebaseQuotaExceeded, CodeExtFirebaseQuotaExceeded, 429, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 60, 3}, ErrServiceDependency, LayerExternal,
			"Notification quota exceeded.",
			"Bildirishnoma limiti oshdi.",
			"Превышен лимит уведомлений."},
		{ErrExtFirebaseUnavailable, CodeExtFirebaseUnavailable, 503, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 30, 5}, ErrServiceDependency, LayerExternal,
			"Notification service temporarily unavailable.",
			"Bildirishnoma servisi vaqtincha mavjud emas.",
			"Сервис уведомлений временно недоступен."},

		// ================================================================
		// Telegram (7011-7020)
		// ================================================================
		{ErrExtTelegramAPIError, CodeExtTelegramAPIError, 502, SeverityMedium, CategoryExternal,
			RetryPolicy{true, 10, 2}, ErrServiceDependency, LayerExternal,
			"Telegram notification failed.",
			"Telegram xabarnoma yuborishda xatolik.",
			"Ошибка отправки Telegram уведомления."},
		{ErrExtTelegramTimeout, CodeExtTelegramTimeout, 504, SeverityMedium, CategoryExternal,
			RetryPolicy{true, 15, 3}, ErrServiceDependency, LayerExternal,
			"Telegram request timed out.",
			"Telegram so'rov vaqti tugadi.",
			"Время ожидания запроса Telegram истекло."},
		{ErrExtTelegramConnection, CodeExtTelegramConnection, 502, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 10, 3}, ErrServiceDependency, LayerExternal,
			"Cannot connect to Telegram.",
			"Telegramga ulanib bo'lmadi.",
			"Не удалось подключиться к Telegram."},
		{ErrExtTelegramRateLimit, CodeExtTelegramRateLimit, 429, SeverityMedium, CategoryExternal,
			RetryPolicy{true, 60, 2}, ErrServiceDependency, LayerExternal,
			"Telegram rate limit exceeded.",
			"Telegram so'rovlar limiti oshdi.",
			"Превышен лимит запросов Telegram."},

		// ================================================================
		// Asynq (7021-7030)
		// ================================================================
		{ErrExtAsynqEnqueueFailed, CodeExtAsynqEnqueueFailed, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Background task failed to queue.",
			"Fon vazifasi navbatga qo'yilmadi.",
			"Фоновая задача не была поставлена в очередь."},
		{ErrExtAsynqConnection, CodeExtAsynqConnection, 500, SeverityCritical, CategoryExternal,
			RetryPolicy{true, 10, 5}, ErrServiceDependency, LayerExternal,
			"Task queue connection failed.",
			"Vazifalar navbatiga ulanishda xatolik.",
			"Ошибка подключения к очереди задач."},
		{ErrExtAsynqTimeout, CodeExtAsynqTimeout, 504, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Task queue operation timed out.",
			"Vazifalar navbati operatsiyasi vaqti tugadi.",
			"Время ожидания операции очереди задач истекло."},
		{ErrExtAsynqPayloadError, CodeExtAsynqPayloadError, 400, SeverityLow, CategoryValidation,
			RetryPolicy{false, 0, 0}, ErrServiceValidation, LayerExternal,
			"Invalid task payload.",
			"Vazifa ma'lumotlari noto'g'ri.",
			"Недопустимые данные задачи."},

		// ================================================================
		// EventBus (7031-7040)
		// ================================================================
		{ErrExtEventBusPublishFailed, CodeExtEventBusPublishFailed, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Event publish failed.",
			"Hodisa nashr qilishda xatolik.",
			"Ошибка публикации события."},
		{ErrExtEventBusConnection, CodeExtEventBusConnection, 500, SeverityCritical, CategoryExternal,
			RetryPolicy{true, 10, 5}, ErrServiceDependency, LayerExternal,
			"Event bus connection failed.",
			"Hodisalar magistraliga ulanishda xatolik.",
			"Ошибка подключения к шине событий."},
		{ErrExtEventBusTimeout, CodeExtEventBusTimeout, 504, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Event bus operation timed out.",
			"Hodisalar magistrali operatsiyasi vaqti tugadi.",
			"Время ожидания шины событий истекло."},
	}

	for _, c := range codes {
		registerCode(c)
	}
}

// registerRepoRetryPolicies adds retry policies for existing repo/service/handler codes.
func registerRepoRetryPolicies() {
	policies := map[string]RetryPolicy{
		// Repo layer — retryable
		ErrRepoTimeout:    {true, 5, 3},
		ErrRepoConnection: {true, 10, 5},

		// Service layer
		ErrServiceDependency: {true, 10, 3},

		// Handler layer
		ErrHandlerServiceUnavailable: {true, 30, 5},
		ErrHandlerTooManyRequests:    {true, 60, 3},
		ErrHandlerInternal:           {true, 10, 3},
	}

	regMu.Lock()
	defer regMu.Unlock()
	for code, policy := range policies {
		domainRetryPolicies[code] = policy
	}
}

func registerCode(c domainCodeEntry) {
	ConfigureError(c.code, ErrorDetailConfig{
		Message:    UserMessage{En: c.en, Uz: c.uz, Ru: c.ru},
		HTTPStatus: c.httpStatus,
	})
	regMu.Lock()
	defer regMu.Unlock()
	domainNumericCodes[c.code] = c.numeric
	domainSeverities[c.code] = c.severity
	domainCategories[c.code] = c.category
	domainRetryPolicies[c.code] = c.retry
	if c.serviceCode != "" {
		domainToServiceCode[c.code] = c.serviceCode
	}
	if c.layer != "" {
		domainLayers[c.code] = c.layer
	}
}

// GetRetryPolicy returns retry policy for an error code.
func GetRetryPolicy(code string) RetryPolicy {
	if p, ok := lookupRetryPolicy(code); ok {
		return p
	}
	if IsRetryable(code) {
		return RetryPolicy{Retryable: true, RetryAfter: 10, MaxRetries: 3}
	}
	return RetryPolicy{}
}

// GetDomainNumericCode returns numeric code for a domain error code, or empty string.
func GetDomainNumericCode(code string) string {
	numeric, _ := lookupNumericCode(code)
	return numeric
}

// GetDomainServiceCode returns the service error code a domain code maps to.
func GetDomainServiceCode(code string) string {
	if sc, ok := lookupServiceCode(code); ok {
		return sc
	}
	return ErrServiceUnknown
}
