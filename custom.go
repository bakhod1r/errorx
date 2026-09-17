package errorx

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// CustomError describes one application-defined error code and everything the
// registry needs to know about it. It is the same shape as [DomainCode] — the
// name is the layer-neutral one, because an application registers codes for
// every layer, not only the domain.
//
//	errorx.MustRegisterError(errorx.CustomError{
//		Code:        "WALLET_INSUFFICIENT_FUNDS",
//		Numeric:     "6001",
//		HTTPStatus:  409,
//		Severity:    errorx.SeverityMedium,
//		Category:    errorx.CategoryBusiness,
//		Layer:       errorx.LayerDomain,
//		ServiceCode: errorx.ErrServiceBusinessRule,
//		Message: errorx.UserMessage{
//			En: "Your balance is too low for this transfer.",
//			Uz: "Balansingiz bu o'tkazma uchun yetarli emas.",
//			Ru: "На балансе недостаточно средств для перевода.",
//		},
//	})
//
//	err := errorx.New("WALLET_INSUFFICIENT_FUNDS", "transfer rejected")
//
// From then on the code answers like any built-in one: [GetSeverity],
// [GetCategory], [GetLayer], [GetHTTPStatus], [GetNumericCode],
// [GetUserMessage], [IsRetryable], and [GetRetryPolicy] all resolve it, and
// [WriteProblem] renders it with its registered status and localized title.
//
// The 6xxx numeric range is left free for application codes; errorx itself uses
// 1xxx-5xxx and 8xxx-9xxx.
type CustomError = DomainCode

// Defaults applied by [RegisterError] when a field is left zero.
const (
	defaultCustomHTTPStatus = 500
	defaultCustomSeverity   = SeverityMedium
	defaultCustomCategory   = CategorySystem
)

// RegisterError adds an application error code to the registry, overwriting any
// previous registration of the same code, and returns what is wrong with the
// definition rather than registering something the rest of the package cannot
// answer for.
//
// Zero fields are filled in: HTTPStatus becomes 500, Severity becomes
// [SeverityMedium], Category becomes [CategorySystem], and Layer is derived from
// the code prefix the way [GetLayer] derives it.
//
// It is safe to call concurrently with error construction; registration during
// startup is still the sane order.
func RegisterError(c CustomError) error {
	normalized, err := normalizeCustomError(c)
	if err != nil {
		return err
	}
	RegisterDomainCode(normalized)
	return nil
}

// RegisterErrors registers a batch atomically: every definition is validated
// first, and if any one of them is rejected none are registered. That keeps a
// typo in the tenth code from leaving the first nine live.
func RegisterErrors(codes ...CustomError) error {
	normalized := make([]CustomError, 0, len(codes))
	claimed := make(map[string]string, len(codes))

	for _, c := range codes {
		n, err := normalizeCustomError(c)
		if err != nil {
			return err
		}
		// Collisions inside the batch: each code is validated against the
		// registry as it stands, which cannot yet see its siblings.
		if owner, dup := claimed[n.Numeric]; dup && owner != n.Code {
			return fmt.Errorf("errorx: cannot register %q: numeric code %s is also claimed by %q in this batch",
				n.Code, n.Numeric, owner)
		}
		claimed[n.Numeric] = n.Code
		normalized = append(normalized, n)
	}

	for _, n := range normalized {
		RegisterDomainCode(n)
	}
	return nil
}

// MustRegisterError is [RegisterError] for package-level registration, where
// there is no caller to return an error to. It panics on an invalid definition.
func MustRegisterError(c CustomError) {
	if err := RegisterError(c); err != nil {
		panic(err)
	}
}

// MustRegisterErrors is [RegisterErrors] that panics instead of returning.
func MustRegisterErrors(codes ...CustomError) {
	if err := RegisterErrors(codes...); err != nil {
		panic(err)
	}
}

// UnregisterError removes an application code from the registry completely.
// It is [UnregisterDomainCode] under the layer-neutral name.
func UnregisterError(code string) {
	UnregisterDomainCode(code)
}

// IsRegistered reports whether a code has been registered — either by errorx or
// by the application. An unregistered code still works, but answers with
// defaults: numeric code "9999", the generic user message, and no HTTP status.
func IsRegistered(code string) bool {
	_, ok := lookupNumericCode(code)
	return ok
}

// LookupError returns the registered definition of a code.
func LookupError(code string) (CustomError, bool) {
	numeric, ok := lookupNumericCode(code)
	if !ok {
		return CustomError{}, false
	}

	severity, _ := lookupSeverity(code)
	category, _ := lookupCategory(code)
	layer, _ := lookupLayer(code)
	retry, _ := lookupRetryPolicy(code)
	serviceCode, _ := lookupServiceCode(code)

	mu.RLock()
	msg := userMessages[code]
	mu.RUnlock()

	return CustomError{
		Code:        code,
		Numeric:     numeric,
		HTTPStatus:  GetHTTPStatus(code),
		Severity:    severity,
		Category:    category,
		Retry:       retry,
		ServiceCode: serviceCode,
		Layer:       layer,
		Message:     msg,
	}, true
}

// RegisteredErrors returns every registered code, sorted by code, including the
// ones errorx registers for itself. It is the introspection half of the
// registry: an admin endpoint or a startup log can print exactly what this
// process will answer with.
func RegisteredErrors() []CustomError {
	numerics := registeredNumericCodes()

	codes := make([]string, 0, len(numerics))
	for code := range numerics {
		codes = append(codes, code)
	}
	sort.Strings(codes)

	out := make([]CustomError, 0, len(codes))
	for _, code := range codes {
		if def, ok := LookupError(code); ok {
			out = append(out, def)
		}
	}
	return out
}

// normalizeCustomError validates a definition and fills in its defaults.
func normalizeCustomError(c CustomError) (CustomError, error) {
	c.Code = strings.TrimSpace(c.Code)
	c.Numeric = strings.TrimSpace(c.Numeric)

	if c.Code == "" {
		return c, fmt.Errorf("errorx: cannot register an error with an empty code")
	}
	if strings.ContainsAny(c.Code, " \t\n") {
		return c, fmt.Errorf("errorx: cannot register %q: a code must not contain whitespace", c.Code)
	}
	if c.Numeric == "" {
		return c, fmt.Errorf("errorx: cannot register %q: a numeric code is required", c.Code)
	}
	if _, err := strconv.Atoi(c.Numeric); err != nil {
		// The numeric code is sent as a JSON number in the problem document, so
		// a non-integer one would be dropped from every response for this code.
		return c, fmt.Errorf("errorx: cannot register %q: numeric code %q is not an integer", c.Code, c.Numeric)
	}
	if owner := numericCodeOwner(c.Numeric, c.Code); owner != "" {
		return c, fmt.Errorf("errorx: cannot register %q: numeric code %s is already used by %q",
			c.Code, c.Numeric, owner)
	}
	if c.Message.En == "" {
		// English is what every other language falls back to. Without it the
		// code has no user-facing message at all, only the generic fallback.
		return c, fmt.Errorf("errorx: cannot register %q: Message.En is required", c.Code)
	}
	if c.HTTPStatus != 0 && (c.HTTPStatus < 100 || c.HTTPStatus > 599) {
		return c, fmt.Errorf("errorx: cannot register %q: HTTP status %d is not a valid status code",
			c.Code, c.HTTPStatus)
	}
	if c.Retry.Retryable && c.Retry.MaxRetries <= 0 {
		return c, fmt.Errorf("errorx: cannot register %q: marked retryable but allows 0 attempts", c.Code)
	}
	if !c.Retry.Retryable && c.Retry.MaxRetries > 0 {
		return c, fmt.Errorf("errorx: cannot register %q: not retryable but declares %d attempts",
			c.Code, c.Retry.MaxRetries)
	}

	if c.HTTPStatus == 0 {
		c.HTTPStatus = defaultCustomHTTPStatus
	}
	if c.Severity == "" {
		c.Severity = defaultCustomSeverity
	}
	if c.Category == "" {
		c.Category = defaultCustomCategory
	}
	if c.Layer == "" {
		c.Layer = GetLayer(c.Code)
	}
	return c, nil
}

// numericCodeOwner returns the code that already owns a numeric code, ignoring
// the code being registered (re-registering the same code is how an application
// adjusts a definition), or "" when it is free.
func numericCodeOwner(numeric, self string) string {
	tables := []map[string]string{
		repoNumericCodes,
		serviceNumericCodes,
		handlerNumericCodes,
		legacyNumericCodes,
		registeredNumericCodes(),
	}

	for _, table := range tables {
		for code, n := range table {
			if n == numeric && code != self {
				return code
			}
		}
	}
	return ""
}

// customErrorDefinitions returns the registered codes that GetAllErrors does not
// already list from its static tables.
func customErrorDefinitions(known map[string]bool) []ErrorDefinition {
	defs := make([]ErrorDefinition, 0)

	for _, c := range RegisteredErrors() {
		if known[c.Code] {
			continue
		}
		message := c.Message.En
		if message == "" {
			message = getUserMessage(c.Code)
		}
		defs = append(defs, ErrorDefinition{
			Code:        c.Code,
			NumericCode: c.Numeric,
			Message:     message,
			Layer:       layerLabel(c.Layer),
			Category:    string(c.Category),
			HTTPStatus:  c.HTTPStatus,
		})
	}
	return defs
}

// layerLabel renders a layer the way the static ErrorDefinition tables do
// ("Repository", not "REPOSITORY"), so a filter by layer matches either kind.
func layerLabel(layer ErrorLayer) string {
	if layer == "" {
		return "General"
	}
	s := string(layer)
	return string(s[0]) + strings.ToLower(s[1:])
}
