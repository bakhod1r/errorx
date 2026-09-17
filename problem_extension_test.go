package errorx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// RFC 9457 §3.2 puts extension members beside the standard ones, not under a
// nested object, so a client reads them off the top level of the document.
func TestProblemExtensionsAreTopLevelMembers(t *testing.T) {
	err := New(ErrHandlerTooManyRequests, "quota exhausted").
		WithExtension("quota_limit", 1000).
		WithExtension("quota_remaining", 0)

	body, marshalErr := json.Marshal(err.Problem("/v1/messages"))
	if marshalErr != nil {
		t.Fatalf("Marshal: %v", marshalErr)
	}

	var document map[string]any
	if unmarshalErr := json.Unmarshal(body, &document); unmarshalErr != nil {
		t.Fatalf("Unmarshal: %v", unmarshalErr)
	}

	if document["quota_limit"] != float64(1000) {
		t.Fatalf("quota_limit = %v, want it at the top level", document["quota_limit"])
	}
	if _, nested := document["extensions"]; nested {
		t.Fatal("extensions must not be rendered as a nested object")
	}
	if document["status"] != float64(429) {
		t.Fatalf("status = %v, want 429", document["status"])
	}
}

// The numeric code is the machine-facing half of the code, and it is a JSON
// number: a client switching on it must never have to parse a string.
func TestProblemCarriesTheNumericCode(t *testing.T) {
	body, err := json.Marshal(New(ErrHandlerNotFound, "").Problem("/v1/users/7"))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var document map[string]any
	if unmarshalErr := json.Unmarshal(body, &document); unmarshalErr != nil {
		t.Fatalf("Unmarshal: %v", unmarshalErr)
	}

	numeric, isNumber := document["numeric_code"].(float64)
	if !isNumber {
		t.Fatalf("numeric_code = %#v, want a JSON number", document["numeric_code"])
	}
	if numeric != 4004 {
		t.Fatalf("numeric_code = %v, want 4004", numeric)
	}
	if document["code"] != ErrHandlerNotFound {
		t.Fatalf("code = %v, want the string code alongside it", document["code"])
	}

	var received Problem
	if unmarshalErr := json.Unmarshal(body, &received); unmarshalErr != nil {
		t.Fatalf("Unmarshal into Problem: %v", unmarshalErr)
	}
	if received.NumericCode != 4004 {
		t.Fatalf("NumericCode = %d, want 4004", received.NumericCode)
	}
	if _, leaked := received.Extensions["numeric_code"]; leaked {
		t.Fatal("numeric_code is a standard member, not an extension")
	}
}

// An unregistered code still answers with the registry's fallback numeric
// rather than with nothing at all.
func TestProblemNumericCodeForUnregisteredCode(t *testing.T) {
	problem := New("TOTALLY_UNREGISTERED", "boom").Problem("")
	if problem.NumericCode != 9999 {
		t.Fatalf("NumericCode = %d, want the 9999 fallback", problem.NumericCode)
	}
}

// A numeric that is not an integer cannot be sent as a number, and must not be
// sent as a string in its place — the registry check is what keeps that case
// out of production.
func TestNonIntegerNumericCodeIsOmittedAndFlagged(t *testing.T) {
	const code = "TEST_BAD_NUMERIC"
	defer UnregisterDomainCode(code)
	RegisterDomainCode(DomainCode{
		Code: code, Numeric: "4xx", HTTPStatus: http.StatusBadRequest,
		Severity: SeverityLow, Category: CategoryValidation,
		Message: UserMessage{En: "Bad.", Uz: "Yomon.", Ru: "Плохо."},
	})

	body, err := json.Marshal(New(code, "").Problem(""))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if strings.Contains(string(body), "numeric_code") {
		t.Fatalf("numeric_code must be omitted, not sent as a string: %s", body)
	}

	var flagged bool
	for _, problem := range ValidateRegistry() {
		if problem.Code == code && strings.Contains(problem.Problem, "not an integer") {
			flagged = true
		}
	}
	if !flagged {
		t.Fatal("ValidateRegistry should report a numeric code that is not an integer")
	}
}

// An extension must never be able to rewrite the status or code a client
// branches on.
func TestProblemExtensionCannotOverwriteReservedMembers(t *testing.T) {
	err := New(ErrHandlerNotFound, "").
		WithExtension("status", 200).
		WithExtension("code", "PRETEND_OK")

	if len(err.Extensions) != 0 {
		t.Fatalf("Extensions = %v, want reserved keys to be refused", err.Extensions)
	}

	problem := err.Problem("").WithExtension("title", "overwritten")
	if problem.Title == "overwritten" {
		t.Fatal("a reserved key must not reach the document")
	}

	body, _ := json.Marshal(problem)
	var document map[string]any
	if unmarshalErr := json.Unmarshal(body, &document); unmarshalErr != nil {
		t.Fatalf("Unmarshal: %v", unmarshalErr)
	}
	if document["status"] != float64(404) {
		t.Fatalf("status = %v, want 404", document["status"])
	}
}

// A client built on errorx reads back exactly what a server on errorx sent.
func TestProblemRoundTripsThroughJSON(t *testing.T) {
	sent := New(ErrHandlerBadRequest, "").
		WithDetails("order_id must be a UUID").
		WithExtension("docs_url", "https://example.com/errors/bad-request").
		Problem("/v1/orders")

	body, marshalErr := json.Marshal(sent)
	if marshalErr != nil {
		t.Fatalf("Marshal: %v", marshalErr)
	}

	var received Problem
	if unmarshalErr := json.Unmarshal(body, &received); unmarshalErr != nil {
		t.Fatalf("Unmarshal: %v", unmarshalErr)
	}

	if received.Code != sent.Code || received.Status != sent.Status || received.Detail != sent.Detail {
		t.Fatalf("round trip lost a standard member: %+v", received)
	}
	if received.Extensions["docs_url"] != "https://example.com/errors/bad-request" {
		t.Fatalf("Extensions = %v, want the docs_url member back", received.Extensions)
	}
	if _, leaked := received.Extensions["status"]; leaked {
		t.Fatal("a standard member must not be collected as an extension")
	}
}

func TestWriteProblemSetsSecurityAndRetryHeaders(t *testing.T) {
	t.Run("nosniff on every problem", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		if err := WriteProblem(recorder, New(ErrHandlerNotFound, ""), "/v1/users/7"); err != nil {
			t.Fatalf("WriteProblem: %v", err)
		}
		if got := recorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
		}
		if got := recorder.Header().Get("Content-Type"); got != ProblemMediaType {
			t.Fatalf("Content-Type = %q, want %q", got, ProblemMediaType)
		}
	})

	t.Run("an explicit delay is sent whatever the status", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		err := New(ErrHandlerTooManyRequests, "").WithRetryAfter(90 * time.Second)
		if writeErr := WriteProblem(recorder, err, ""); writeErr != nil {
			t.Fatalf("WriteProblem: %v", writeErr)
		}
		if got := recorder.Header().Get("Retry-After"); got != "90" {
			t.Fatalf("Retry-After = %q, want 90", got)
		}
	})

	t.Run("a sub-second delay rounds up to one second", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		err := New(ErrHandlerServiceUnavailable, "").WithRetryAfter(200 * time.Millisecond)
		if writeErr := WriteProblem(recorder, err, ""); writeErr != nil {
			t.Fatalf("WriteProblem: %v", writeErr)
		}
		if got := recorder.Header().Get("Retry-After"); got != "1" {
			t.Fatalf("Retry-After = %q, want 1", got)
		}
	})

	t.Run("no delay for a failure the registry calls final", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		if err := WriteProblem(recorder, New(ErrHandlerNotFound, ""), ""); err != nil {
			t.Fatalf("WriteProblem: %v", err)
		}
		if got := recorder.Header().Get("Retry-After"); got != "" {
			t.Fatalf("Retry-After = %q, want it absent", got)
		}
	})

	t.Run("the status does not gate the header", func(t *testing.T) {
		// A 504 the registry calls retryable earns a delay as much as a 503 does.
		recorder := httptest.NewRecorder()
		if err := WriteProblem(recorder, New(ErrTimeout, ""), ""); err != nil {
			t.Fatalf("WriteProblem: %v", err)
		}
		if recorder.Code != http.StatusGatewayTimeout {
			t.Fatalf("status = %d, want 504", recorder.Code)
		}
		if got := recorder.Header().Get("Retry-After"); got == "" {
			t.Fatal("a retryable 504 should carry a delay")
		}
	})
}

// The retryable member and the Retry-After header answer the same question, so
// they read from one source and cannot contradict each other.
func TestProblemRetryableMatchesTheHeader(t *testing.T) {
	tests := []struct {
		name          string
		code          string
		wantRetryable bool
	}{
		{"a timeout is worth repeating", ErrTimeout, true},
		{"so is a lost connection", ErrRepoConnection, true},
		{"a missing resource is not", ErrHandlerNotFound, false},
		{"neither is bad input", ErrValidation, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			if err := WriteProblem(recorder, New(test.code, ""), ""); err != nil {
				t.Fatalf("WriteProblem: %v", err)
			}

			var document map[string]any
			if err := json.Unmarshal(recorder.Body.Bytes(), &document); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}

			retryable, present := document["retryable"]
			if test.wantRetryable {
				if retryable != true {
					t.Fatalf("retryable = %v, want true", retryable)
				}
			} else if present {
				t.Fatalf("retryable = %v, want the member omitted", retryable)
			}

			// The header may be absent even when retryable is true — the policy
			// need not name a delay — but it must never be present otherwise.
			if got := recorder.Header().Get("Retry-After"); got != "" && !test.wantRetryable {
				t.Fatalf("Retry-After = %q on a failure that is not retryable", got)
			}
		})
	}
}

func TestWriteProblemCtxCarriesRequestIDAndLanguage(t *testing.T) {
	ctx := WithLanguage(context.Background(), "uz")
	ctx = context.WithValue(ctx, ContextKeyRequestID, "req-42")

	recorder := httptest.NewRecorder()
	if err := WriteProblemCtx(ctx, recorder, New(ErrNotFound, ""), "/v1/users/7"); err != nil {
		t.Fatalf("WriteProblemCtx: %v", err)
	}

	var document map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &document); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if document["request_id"] != "req-42" {
		t.Fatalf("request_id = %v, want it echoed from the context", document["request_id"])
	}
	title, _ := document["title"].(string)
	if title != "So'ralgan resurs topilmadi." {
		t.Fatalf("title = %q, want the Uzbek message", title)
	}
}

// An error that never passed through errorx is opaque, but it is still worth
// correlating with the logs.
func TestWriteProblemCtxRedactsForeignErrorsButKeepsRequestID(t *testing.T) {
	ctx := context.WithValue(context.Background(), ContextKeyRequestID, "req-7")

	recorder := httptest.NewRecorder()
	foreign := errString("dial tcp 10.0.0.5:5432: connection refused")
	if err := WriteProblemCtx(ctx, recorder, foreign, "/v1/orders"); err != nil {
		t.Fatalf("WriteProblemCtx: %v", err)
	}

	body := recorder.Body.String()
	if strings.Contains(body, "10.0.0.5") {
		t.Fatalf("body leaked an internal address: %s", body)
	}
	if !strings.Contains(body, "req-7") {
		t.Fatalf("body should carry the request id: %s", body)
	}
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
}

func TestWriteProblemRequestReadsAcceptLanguage(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/v1/users/7", nil)
	request.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.5")

	recorder := httptest.NewRecorder()
	if err := WriteProblemRequest(recorder, request, New(ErrNotFound, "")); err != nil {
		t.Fatalf("WriteProblemRequest: %v", err)
	}

	var problem Problem
	if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if problem.Title != "Запрашиваемый ресурс не найден." {
		t.Fatalf("Title = %q, want the Russian message", problem.Title)
	}
	if problem.Instance != "/v1/users/7" {
		t.Fatalf("Instance = %q, want the request path", problem.Instance)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
