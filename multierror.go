package errorx

import (
	"errors"
	"fmt"
	"strings"
)

// ============================================================================
// Validation errors: many field failures, one response
// ============================================================================

// FieldError is one field-level validation failure.
//
// Unlike most of AppError, these fields ARE sent to clients: telling a caller
// which field is wrong is the entire point. Never put internal detail here.
type FieldError struct {
	// Field is the input path that failed, e.g. "email" or "items[2].qty".
	Field string `json:"field"`
	// Code is the errorx code for this specific failure.
	Code string `json:"code"`
	// Message is the localized, user-facing explanation.
	Message string `json:"message"`
}

// Error implements error so a single FieldError can travel on its own.
func (f FieldError) Error() string {
	return fmt.Sprintf("%s: %s", f.Field, f.Message)
}

// ValidationBuilder collects field failures so a request can be rejected once
// with every problem listed, instead of one round trip per mistake.
//
// The zero value is not usable; call [NewValidation]. A builder is not safe for
// concurrent use — validate on one goroutine.
type ValidationBuilder struct {
	fields []FieldError
	lang   string
}

// NewValidation returns an empty validation builder.
func NewValidation() *ValidationBuilder {
	return &ValidationBuilder{}
}

// WithLang sets the language used to resolve registry messages for codes added
// without explicit text. It defaults to English.
func (v *ValidationBuilder) WithLang(lang string) *ValidationBuilder {
	v.lang = lang
	return v
}

// Add records a failure for field. An empty message is resolved from the
// registry for code, so callers can lean on the codes they already registered.
func (v *ValidationBuilder) Add(field, code, message string) *ValidationBuilder {
	if message == "" {
		message = GetUserMessage(code, v.lang)
	}
	v.fields = append(v.fields, FieldError{Field: field, Code: code, Message: message})
	return v
}

// AddErr records err as a failure for field, reusing err's code and user
// message when it is an AppError.
func (v *ValidationBuilder) AddErr(field string, err error) *ValidationBuilder {
	if err == nil {
		return v
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		return v.Add(field, appErr.Type, appErr.UserMsg)
	}

	// A plain error carries no code and no safe user text. Err() would happily
	// ship err.Error() to the client, so classify it as generic validation and
	// keep the raw text internal.
	return v.Add(field, ErrValidation, "")
}

// Len reports how many failures have been collected.
func (v *ValidationBuilder) Len() int { return len(v.fields) }

// HasErrors reports whether anything failed.
func (v *ValidationBuilder) HasErrors() bool { return len(v.fields) > 0 }

// Fields returns a copy of the collected failures.
func (v *ValidationBuilder) Fields() []FieldError {
	out := make([]FieldError, len(v.fields))
	copy(out, v.fields)
	return out
}

// Err returns the collected failures as a single AppError, or nil if nothing
// failed — so `if err := v.Err(); err != nil` is the whole calling convention.
//
// The result is an ordinary ErrValidation AppError with its Validation slice
// populated, which means every existing handler, hook, and reporter treats it
// like any other error.
func (v *ValidationBuilder) Err() *AppError {
	if len(v.fields) == 0 {
		return nil
	}

	appErr := AutoSourceSkip(New(ErrValidation, v.summary()), 1)
	appErr.Validation = v.Fields()
	return appErr
}

// summary builds the internal developer message.
func (v *ValidationBuilder) summary() string {
	names := make([]string, 0, len(v.fields))
	for _, f := range v.fields {
		names = append(names, f.Field)
	}
	return fmt.Sprintf("validation failed for %d field(s): %s",
		len(v.fields), strings.Join(names, ", "))
}

// GetValidationErrors returns the field failures carried by err, or nil. It
// looks through wrapping, so a validation error keeps its detail after being
// mapped up through the layers.
func GetValidationErrors(err error) []FieldError {
	// The outermost AppError is usually a layer mapping that carries no field
	// list of its own, so stopping at the first match would report nothing.
	// Keep descending until a link actually holds the failures.
	for e := err; e != nil; e = errors.Unwrap(e) {
		var appErr *AppError
		if errors.As(e, &appErr) && len(appErr.Validation) > 0 {
			return appErr.Validation
		}

		// errors.Unwrap does not traverse an aggregate, so branch into it here.
		//nolint:errorlint // the aggregate itself; wrapped ones are reached by the loop
		if m, ok := e.(*MultiError); ok {
			for _, child := range m.Errors {
				if v := GetValidationErrors(child); len(v) > 0 {
					return v
				}
			}
			return nil
		}
	}
	return nil
}

// ============================================================================
// Aggregate errors: many operations, one failure value
// ============================================================================

// MultiError carries several independent failures — a batch, a fan-out, a set
// of parallel calls — while still behaving like the single most serious one.
//
// The embedded *AppError is the dominant error, so HTTPStatus, UserMsg, Type,
// and the metadata helpers all answer as they would for that error alone.
// [MultiError.Unwrap] exposes the full set to errors.Is and errors.As.
//
// It is a distinct type because it has to be: a type cannot have both
// Unwrap() error and Unwrap() []error, and AppError already has the first.
type MultiError struct {
	*AppError
	// Errors holds every failure, in the order given to [Join].
	Errors []error
}

// Join combines errors into one. Nil entries are dropped; if nothing is left it
// returns nil, and if exactly one error is left it returns that error unchanged
// rather than wrapping a single failure in aggregate machinery.
//
// A nested MultiError is flattened, so joining results of joins does not build
// a tree that later readers have to walk.
func Join(errs ...error) error {
	flat := make([]error, 0, len(errs))
	for _, err := range errs {
		if err == nil {
			continue
		}
		//nolint:errorlint // only a directly-passed aggregate flattens; one
		// merely wrapped inside another error keeps its own identity.
		if m, ok := err.(*MultiError); ok {
			flat = append(flat, m.Errors...)
			continue
		}
		flat = append(flat, err)
	}

	switch len(flat) {
	case 0:
		return nil
	case 1:
		return flat[0]
	}

	return &MultiError{
		AppError: dominant(flat),
		Errors:   flat,
	}
}

// Unwrap exposes every joined error, which is what makes errors.Is and
// errors.As search all of them.
func (m *MultiError) Unwrap() []error { return m.Errors }

// As resolves *AppError targets to the dominant error.
//
// Without this, errors.As would walk the joined list and return whichever
// AppError happened to come first, so GetCode and HTTPStatus would report an
// arbitrary member instead of the one the response is built from.
func (m *MultiError) As(target any) bool {
	p, ok := target.(**AppError)
	if !ok || m.AppError == nil {
		return false
	}
	*p = m.AppError
	return true
}

// Error summarizes the aggregate.
func (m *MultiError) Error() string {
	parts := make([]string, 0, len(m.Errors))
	for _, err := range m.Errors {
		parts = append(parts, err.Error())
	}
	return fmt.Sprintf("%d errors: %s", len(m.Errors), strings.Join(parts, "; "))
}

// dominant picks the error whose classification the aggregate should adopt:
// highest severity first, then highest HTTP status, then earliest.
//
// The tie-break on status matters. Several errors of equal severity are common
// in a batch, and answering 500 rather than 404 is the safer of the two wrong
// answers.
func dominant(errs []error) *AppError {
	var best *AppError

	for _, err := range errs {
		var candidate *AppError
		if !errors.As(err, &candidate) {
			continue
		}
		if best == nil || outranks(candidate, best) {
			best = candidate
		}
	}

	if best == nil {
		// Nothing in the set was an AppError. Synthesize one so the aggregate
		// still has a code, a status, and a user message.
		return New(ErrInternal, "multiple errors occurred")
	}
	return best
}

func outranks(candidate, best *AppError) bool {
	cr, br := severityRank(candidate.GetSeverity()), severityRank(best.GetSeverity())
	if cr != br {
		return cr > br
	}
	return candidate.HTTPStatus > best.HTTPStatus
}

// severityRank orders severities so they can be compared numerically.
func severityRank(s ErrorSeverity) int {
	switch s {
	case SeverityCritical:
		return 4
	case SeverityHigh:
		return 3
	case SeverityMedium:
		return 2
	case SeverityLow:
		return 1
	case SeverityInfo:
		return 0
	default:
		return 0
	}
}

// ============================================================================
// Inspecting joined errors
// ============================================================================

// Flatten returns every AppError reachable from err, including the members of
// any MultiError. A plain error contributes nothing.
//
// This is what metrics and hooks need: counting an aggregate once would
// undercount by however many failures it contains.
func Flatten(err error) []*AppError {
	if err == nil {
		return nil
	}

	var out []*AppError
	seen := make(map[*AppError]bool)

	var walk func(error)
	walk = func(e error) {
		if e == nil {
			return
		}

		if m, ok := e.(*MultiError); ok { //nolint:errorlint // the aggregate itself, not one it wraps
			for _, child := range m.Errors {
				walk(child)
			}
			return
		}

		// A nil *AppError stored in a non-nil error interface is the classic Go
		// trap, and `return HandleError(...)` from an adapter produces one every
		// time the underlying call succeeded. errors.As happily matches it, so
		// guard here rather than panicking on the first field access.
		var appErr *AppError
		if errors.As(e, &appErr) && appErr != nil && !seen[appErr] {
			seen[appErr] = true
			out = append(out, appErr)
		}
	}

	walk(err)
	return out
}

// AllCodes returns the code of every error in err, de-duplicated, in order.
func AllCodes(err error) []string {
	appErrs := Flatten(err)
	out := make([]string, 0, len(appErrs))
	seen := make(map[string]bool, len(appErrs))

	for _, e := range appErrs {
		if e.Type == "" || seen[e.Type] {
			continue
		}
		seen[e.Type] = true
		out = append(out, e.Type)
	}
	return out
}

// HasCode reports whether code appears anywhere in err, including inside a
// MultiError.
//
// This is the deep counterpart to [Is], which answers only for the dominant
// error. Reach for HasCode when any occurrence should trigger a branch.
func HasCode(err error, code string) bool {
	for _, e := range Flatten(err) {
		if e.Type == code {
			return true
		}
	}
	return false
}

// Split partitions err into the failures worth retrying and the ones that are
// final, so a caller can redo the recoverable half of a batch instead of
// redoing all of it or none of it.
func Split(err error) (retryable, fatal []*AppError) {
	for _, e := range Flatten(err) {
		if e.IsRetryable() {
			retryable = append(retryable, e)
		} else {
			fatal = append(fatal, e)
		}
	}
	return retryable, fatal
}

// IsRetryable reports whether the whole aggregate can be retried, which
// requires every member to be retryable.
//
// Retrying a batch that contains one permanent failure just reproduces that
// failure, so a single fatal member makes the aggregate fatal. Use [Split] to
// retry the recoverable part instead.
func (m *MultiError) IsRetryable() bool {
	if len(m.Errors) == 0 {
		return false
	}
	for _, err := range m.Errors {
		var appErr *AppError
		if !errors.As(err, &appErr) || !appErr.IsRetryable() {
			return false
		}
	}
	return true
}
