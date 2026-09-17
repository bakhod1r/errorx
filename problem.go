package errorx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// ProblemMediaType is the media type RFC 9457 defines for problem details.
// Responses carrying a Problem must use it instead of application/json.
const ProblemMediaType = "application/problem+json"

// Problem is the RFC 9457 (Problem Details for HTTP APIs) representation of an
// AppError — the only shape of an AppError that is ever safe to send to a
// client.
//
// It exists so the wire format is decoupled from the internal struct: renaming
// an AppError field must never change what clients parse, and an internal field
// added later must never leak by default. Type, Title, Status, Detail, and
// Instance are the RFC's own members; Code and Validation are extension
// members, which RFC 9457 §3.2 explicitly permits.
type Problem struct {
	// Type is a URI identifying the problem type. It is "about:blank" until
	// SetProblemBaseURI names a base, which is what the RFC prescribes for a
	// problem with no dereferenceable documentation.
	Type string `json:"type"`
	// Title is a short, human-readable summary of the problem type. It is the
	// localized user message, never the internal developer message.
	Title string `json:"title"`
	// Status is the HTTP status code, repeated here for consumers that only
	// have the body. It always matches the response's status line.
	Status int `json:"status"`
	// Detail explains this specific occurrence. It carries AppError.Details,
	// which is written for the client; AppError.Message is internal and is
	// never used here.
	Detail string `json:"detail,omitempty"`
	// Instance is a URI identifying this specific occurrence, typically the
	// request path.
	Instance string `json:"instance,omitempty"`
	// Code is the stable errorx code, e.g. "HANDLER_NOT_FOUND". Clients branch
	// on this rather than on the type URI or the status.
	Code string `json:"code,omitempty"`
	// NumericCode is the same failure as a number, e.g. 4041 — the registry's
	// numeric code for Code. It is a JSON number rather than a string, so a
	// client can switch on it or range over a block without parsing, and it is
	// omitted rather than sent as a string when a code's registered numeric is
	// not an integer. ValidateRegistry rejects that case at startup, so in a
	// validated registry it is always present.
	NumericCode int `json:"numeric_code,omitempty"`
	// Retryable says whether repeating the request can succeed, as the code's
	// registered retry policy defines it. It is the most actionable member in
	// the document: without it a client guesses from the status, and the status
	// does not know — one 500 is a transient deadlock, the next is a nil map.
	//
	// It is present only when true, so its absence means "do not retry". A
	// client that sees it should still honor Retry-After, which carries the
	// delay for the same failure.
	Retryable bool `json:"retryable,omitempty"`
	// Validation lists the field-level failures behind a validation error.
	Validation []FieldError `json:"validation,omitempty"`
	// Extensions are the remaining extension members. They are flattened into
	// the document's top level on the wire — RFC 9457 §3.2 places extensions
	// beside the standard members, not in a nested object — and a key that
	// collides with a standard member is dropped rather than allowed to
	// overwrite it.
	Extensions map[string]any `json:"-"`
}

// problemReserved is the set of member names an extension may not claim: the
// RFC's five plus the two errorx defines.
var problemReserved = map[string]bool{
	"type":         true,
	"title":        true,
	"status":       true,
	"detail":       true,
	"instance":     true,
	"code":         true,
	"numeric_code": true,
	"retryable":    true,
	"validation":   true,
}

// problemWire exists only to give MarshalJSON and UnmarshalJSON a struct with
// the same fields but no methods, so encoding/json does not recurse.
type problemWire Problem

// MarshalJSON renders the problem with its extension members flattened into the
// top level, as RFC 9457 §3.2 requires.
//
// The standard members keep their declared order and the extensions follow in
// sorted order, so the same problem always produces the same bytes. JSON itself
// does not care, but a documented example, a golden-file test, and an HTTP cache
// key all do.
func (p Problem) MarshalJSON() ([]byte, error) {
	base, err := json.Marshal(problemWire(p))
	if err != nil {
		return nil, err
	}
	if len(p.Extensions) == 0 {
		return base, nil
	}

	// Every member the struct can write is a reserved name, so refusing the
	// reserved set is enough to guarantee no key is written twice.
	keys := make([]string, 0, len(p.Extensions))
	for key := range p.Extensions {
		if problemReserved[key] {
			continue
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return base, nil
	}
	sort.Strings(keys)

	var buffer bytes.Buffer
	buffer.Write(base[:len(base)-1]) // everything but the closing brace
	for _, key := range keys {
		value, err := json.Marshal(p.Extensions[key])
		if err != nil {
			return nil, fmt.Errorf("problem extension %q: %w", key, err)
		}
		if buffer.Len() > 1 {
			buffer.WriteByte(',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, fmt.Errorf("problem extension %q: %w", key, err)
		}
		buffer.Write(name)
		buffer.WriteByte(':')
		buffer.Write(value)
	}
	buffer.WriteByte('}')
	return buffer.Bytes(), nil
}

// UnmarshalJSON parses a problem document, collecting every member that is not
// a standard one into Extensions. It is the inverse of MarshalJSON, so a client
// built on errorx reads back exactly what a server on errorx sent.
func (p *Problem) UnmarshalJSON(data []byte) error {
	var base problemWire
	if err := json.Unmarshal(data, &base); err != nil {
		return err
	}
	*p = Problem(base)

	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	for key, raw := range all {
		if problemReserved[key] {
			continue
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("problem extension %q: %w", key, err)
		}
		if p.Extensions == nil {
			p.Extensions = make(map[string]any, len(all))
		}
		p.Extensions[key] = value
	}
	return nil
}

// WithExtension returns a copy of the problem carrying one more extension
// member. A reserved member name is ignored.
func (p Problem) WithExtension(key string, value any) Problem {
	if problemReserved[key] {
		return p
	}
	extensions := make(map[string]any, len(p.Extensions)+1)
	for k, v := range p.Extensions {
		extensions[k] = v
	}
	extensions[key] = value
	p.Extensions = extensions
	return p
}

var (
	problemMu      sync.RWMutex
	problemBaseURI string
	problemLang    = "en"
)

// SetProblemBaseURI sets the base URI that problem type URIs are built from.
//
// With a base of "https://errors.example.com/", the code HANDLER_NOT_FOUND
// becomes "https://errors.example.com/handler-not-found". With no base — the
// default — every problem reports the RFC's "about:blank", and clients branch
// on the Code member instead. Set it once at startup.
func SetProblemBaseURI(base string) {
	problemMu.Lock()
	problemBaseURI = base
	problemMu.Unlock()
}

// SetProblemLanguage sets the language used for the Title of problems built
// from a code's registered message. Defaults to "en". Set it once at startup;
// for per-request languages, build the Problem and overwrite Title.
func SetProblemLanguage(lang string) {
	problemMu.Lock()
	problemLang = lang
	problemMu.Unlock()
}

// problemTypeURI builds the type URI for a code.
func problemTypeURI(code string) string {
	problemMu.RLock()
	base := problemBaseURI
	problemMu.RUnlock()

	if base == "" || code == "" {
		return "about:blank"
	}
	slug := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + slug
}

// Problem renders the error as RFC 9457 problem details.
//
// instance is the URI of this specific occurrence, normally the request path;
// pass "" to omit it.
func (e *AppError) Problem(instance string) Problem {
	if e == nil {
		return Problem{
			Type:   "about:blank",
			Title:  http.StatusText(http.StatusInternalServerError),
			Status: http.StatusInternalServerError,
		}
	}

	return e.problem(instance, currentProblemLang())
}

// ProblemCtx is Problem with the request's context taken into account: the
// title is rendered in the language the context carries (see WithLanguage), and
// the request ID from the context, if any, becomes a request_id extension
// member so a client can quote one identifier back to support.
func (e *AppError) ProblemCtx(ctx context.Context, instance string) Problem {
	if e == nil {
		return (*AppError)(nil).Problem(instance)
	}

	problem := e.problem(instance, LanguageFromContext(ctx))
	if reqID := GetErrorContext(ctx).RequestID; reqID != "" {
		problem = problem.WithExtension("request_id", reqID)
	}
	return problem
}

// problem builds the document in one place, with the language already resolved.
func (e *AppError) problem(instance, lang string) Problem {
	status := e.problemStatus()

	problem := Problem{
		Type:        problemTypeURI(e.Type),
		Title:       e.problemTitle(status, lang),
		Status:      status,
		Detail:      e.Details,
		Instance:    instance,
		Code:        e.Type,
		NumericCode: e.numericCode(),
		Retryable:   IsRetryable(e.Type),
		Validation:  e.Validation,
	}

	if len(e.Extensions) > 0 {
		problem.Extensions = make(map[string]any, len(e.Extensions))
		for key, value := range e.Extensions {
			if problemReserved[key] {
				continue
			}
			problem.Extensions[key] = value
		}
	}
	return problem
}

// numericCode resolves the numeric code to report, preferring what the error
// carries and falling back to what the registry knows about the code.
//
// A numeric that is not an integer yields 0, which omits the member. That is
// the one type-stable answer available: a client that has switched on a number
// must never be handed a string in its place, and ValidateRegistry rejects such
// a numeric at startup so the case does not reach production.
func (e *AppError) numericCode() int {
	if numeric, err := strconv.Atoi(e.Code); err == nil {
		return numeric
	}
	if numeric, err := strconv.Atoi(GetNumericCode(e.Type)); err == nil {
		return numeric
	}
	return 0
}

// problemStatus resolves the status to report, preferring what the error
// already carries and falling back to what the registry knows about the code.
func (e *AppError) problemStatus() int {
	if e.HTTPStatus != 0 {
		return e.HTTPStatus
	}
	if status := GetHTTPStatus(e.Type); status != 0 {
		return status
	}
	if status := MapToHTTPStatus(e.Type); status != 0 {
		return status
	}
	return http.StatusInternalServerError
}

// problemTitle picks a human-readable summary that is safe to expose.
// AppError.Message is deliberately not a candidate: it is the developer
// message and may name internal machinery.
func (e *AppError) problemTitle(status int, lang string) string {
	// A registered translation wins over UserMsg whenever the caller asked for a
	// language other than the process default: UserMsg was resolved once, at
	// construction time, in whatever language was configured then, and echoing
	// it back to a client that asked for another one is the bug this argument
	// exists to fix.
	if lang != "" && lang != currentProblemLang() {
		if msg := lookupUserMessage(e.Type, lang); msg != "" {
			return msg
		}
	}

	if e.UserMsg != "" {
		return e.UserMsg
	}

	if msg := GetUserMessage(e.Type, lang); msg != "" {
		return msg
	}
	if text := http.StatusText(status); text != "" {
		return text
	}
	return "Error"
}

// MarshalJSON renders the error as RFC 9457 problem details.
//
// Marshaling an AppError directly is therefore safe: the internal fields
// (Message, Fields, Err, Stack, Input, Output) cannot reach a client even by
// accident, and the payload is standards-compliant rather than a dump of Go
// field names. Use Problem(instance) when the occurrence URI is known.
func (e *AppError) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.Problem(""))
}

// WriteProblem writes err to w as an RFC 9457 problem details response: the
// correct status, Content-Type: application/problem+json, and a body carrying
// no internal detail.
//
// A plain error that is not an AppError becomes an opaque 500 — an error that
// never passed through errorx has not been vetted for what it exposes, so its
// text is not sent to the client. Log it before calling.
//
// instance is the URI of this occurrence, normally r.URL.Path; pass "" to omit.
func WriteProblem(w http.ResponseWriter, err error, instance string) error {
	return WriteProblemCtx(context.Background(), w, err, instance)
}

// WriteProblemCtx is WriteProblem with the request's context: the title is
// localized to the language the context carries, and a request ID in the
// context is echoed as a request_id member so the client and the logs name the
// same request.
func WriteProblemCtx(ctx context.Context, w http.ResponseWriter, err error, instance string) error {
	problem, appErr := buildProblem(ctx, err, instance)

	body, marshalErr := json.Marshal(problem)
	if marshalErr != nil {
		return marshalErr
	}

	header := w.Header()
	header.Set("Content-Type", ProblemMediaType)
	// A problem document is attacker-influenced content (a path, a field name)
	// served from the API's own origin; nosniff keeps a browser from deciding
	// it is HTML.
	header.Set("X-Content-Type-Options", "nosniff")
	if seconds := retryAfterSeconds(appErr); seconds > 0 {
		header.Set("Retry-After", strconv.Itoa(seconds))
	}

	w.WriteHeader(problem.Status)
	_, writeErr := w.Write(body)
	return writeErr
}

// WriteProblemRequest is WriteProblemCtx with everything it needs read off the
// request: the context, the path as the instance, and — when the context names
// no language — the client's Accept-Language header.
//
//	if err != nil {
//		return errorx.WriteProblemRequest(w, r, err)
//	}
func WriteProblemRequest(w http.ResponseWriter, r *http.Request, err error) error {
	ctx := r.Context()
	if LanguageFromContext(ctx) == currentProblemLang() {
		if lang := NegotiateLanguage(r.Header.Get("Accept-Language")); lang != "" {
			ctx = WithLanguage(ctx, lang)
		}
	}
	return WriteProblemCtx(ctx, w, err, r.URL.Path)
}

// buildProblem resolves any error into a problem document, returning the
// AppError behind it when there was one so the caller can read its headers off
// the original rather than the redacted document.
func buildProblem(ctx context.Context, err error, instance string) (Problem, *AppError) {
	var appErr *AppError
	ok := errors.As(err, &appErr)

	switch {
	case err == nil:
		return Problem{
			Type:   "about:blank",
			Title:  http.StatusText(http.StatusInternalServerError),
			Status: http.StatusInternalServerError,
		}, nil
	case ok:
		return appErr.ProblemCtx(ctx, instance), appErr
	default:
		// An error that never passed through errorx has not been vetted for what
		// it exposes, so nothing of it but the fact of failure reaches the client.
		problem := Problem{
			Type:        problemTypeURI(ErrInternal),
			Title:       GetUserMessage(ErrInternal, LanguageFromContext(ctx)),
			Status:      http.StatusInternalServerError,
			Instance:    instance,
			Code:        ErrInternal,
			NumericCode: (&AppError{Type: ErrInternal}).numericCode(),
		}
		if reqID := GetErrorContext(ctx).RequestID; reqID != "" {
			problem = problem.WithExtension("request_id", reqID)
		}
		return problem, nil
	}
}

// retryAfterSeconds resolves the Retry-After value for a response, in seconds.
//
// An explicit WithRetryAfter wins. Otherwise the header comes from the code's
// registered retry policy, and only from a policy that both marks the code
// retryable and names a delay — which is the same source as the document's
// retryable member, so the header and the body can never disagree.
//
// The status is not part of the decision. RFC 9110 §10.2.3 describes the header
// for 503 and 3xx and RFC 6585 for 429, but none of them forbid it elsewhere,
// and a 504 the registry calls retryable is exactly a case where a client
// deserves the delay rather than a guess.
func retryAfterSeconds(e *AppError) int {
	if e == nil {
		return 0
	}
	if e.RetryAfter > 0 {
		return int(math.Ceil(e.RetryAfter.Seconds()))
	}
	if policy := GetRetryPolicy(e.Type); policy.Retryable && policy.RetryAfter > 0 {
		return policy.RetryAfter
	}
	return 0
}

// currentProblemLang reads the configured problem language.
func currentProblemLang() string {
	problemMu.RLock()
	defer problemMu.RUnlock()
	return problemLang
}
