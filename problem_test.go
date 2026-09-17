package errorx_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
)

// resetProblemConfig restores the package defaults so one test's configuration
// cannot leak into the next.
func resetProblemConfig(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		errorx.SetProblemBaseURI("")
		errorx.SetProblemLanguage("en")
	})
}

func TestProblemUsesAboutBlankWithoutBaseURI(t *testing.T) {
	resetProblemConfig(t)

	p := errorx.New(errorx.ErrNotFound, "user lookup failed").Problem("/api/v1/users/42")

	if p.Type != "about:blank" {
		t.Errorf("type = %q, want %q", p.Type, "about:blank")
	}
	if p.Code != errorx.ErrNotFound {
		t.Errorf("code = %q, want %q", p.Code, errorx.ErrNotFound)
	}
	if p.Instance != "/api/v1/users/42" {
		t.Errorf("instance = %q, want %q", p.Instance, "/api/v1/users/42")
	}
	if p.Status != http.StatusNotFound {
		t.Errorf("status = %d, want %d", p.Status, http.StatusNotFound)
	}
}

func TestProblemBuildsTypeURIFromBase(t *testing.T) {
	resetProblemConfig(t)

	tests := []struct {
		name string
		base string
		want string
	}{
		{"trailing slash", "https://errors.example.com/", "https://errors.example.com/not-found"},
		{"no trailing slash", "https://errors.example.com", "https://errors.example.com/not-found"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			errorx.SetProblemBaseURI(tt.base)

			p := errorx.New(errorx.ErrNotFound, "nope").Problem("")
			if p.Type != tt.want {
				t.Errorf("type = %q, want %q", p.Type, tt.want)
			}
		})
	}
}

func TestProblemInstanceOmittedWhenEmpty(t *testing.T) {
	resetProblemConfig(t)

	blob, err := json.Marshal(errorx.New(errorx.ErrNotFound, "nope").Problem(""))
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if strings.Contains(string(blob), "instance") {
		t.Errorf("empty instance was encoded: %s", blob)
	}
}

// The title is the client-facing summary. The developer message must never
// reach it, however tempting the fallback chain looks.
func TestProblemTitleNeverUsesDeveloperMessage(t *testing.T) {
	resetProblemConfig(t)

	appErr := errorx.New(errorx.ErrNotFound, "pg: relation \"users\" does not exist")
	appErr.UserMsg = ""

	p := appErr.Problem("")
	if strings.Contains(p.Title, "relation") {
		t.Errorf("title leaked the developer message: %q", p.Title)
	}
	if p.Title == "" {
		t.Error("title is empty; a fallback should always supply one")
	}
	if p.Detail != "" && strings.Contains(p.Detail, "relation") {
		t.Errorf("detail leaked the developer message: %q", p.Detail)
	}
}

func TestProblemTitlePrefersUserMessage(t *testing.T) {
	resetProblemConfig(t)

	appErr := errorx.New(errorx.ErrNotFound, "internal")
	appErr.UserMsg = "We could not find that account"

	if got := appErr.Problem("").Title; got != "We could not find that account" {
		t.Errorf("title = %q, want the user message", got)
	}
}

// An unregistered code has no status of its own, so the status must still be a
// valid one rather than a zero that would produce a broken response.
func TestProblemStatusFallsBackToInternal(t *testing.T) {
	resetProblemConfig(t)

	appErr := errorx.New("SOME_UNREGISTERED_CODE", "boom")
	appErr.HTTPStatus = 0

	if got := appErr.Problem("").Status; got != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", got, http.StatusInternalServerError)
	}
}

func TestProblemOnNilError(t *testing.T) {
	resetProblemConfig(t)

	var appErr *errorx.AppError

	p := appErr.Problem("/x")
	if p.Status != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", p.Status, http.StatusInternalServerError)
	}
	if p.Type != "about:blank" {
		t.Errorf("type = %q, want %q", p.Type, "about:blank")
	}
}

// Marshaling an AppError directly must produce problem details, not a dump of
// Go field names, and must not carry a single internal field.
func TestAppErrorMarshalsAsProblemDetails(t *testing.T) {
	resetProblemConfig(t)

	appErr := errorx.New(errorx.ErrNotFound, "pg: no rows").
		WithField("user_id", 42).
		WithDetails("user 42 does not exist")
	appErr.Input = map[string]string{"password": "hunter2"}

	blob, err := json.Marshal(appErr)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	encoded := string(blob)

	for _, want := range []string{`"type"`, `"title"`, `"status"`, `"code"`} {
		if !strings.Contains(encoded, want) {
			t.Errorf("payload is missing %s: %s", want, encoded)
		}
	}
	for _, leak := range []string{"hunter2", "user_id", "no rows", `"HTTPStatus"`, `"UserMsg"`, `"Severity"`, `"Category"`, `"Stack"`} {
		if strings.Contains(encoded, leak) {
			t.Errorf("payload leaked %q: %s", leak, encoded)
		}
	}
}

func TestWriteProblemWritesRFC9457Response(t *testing.T) {
	resetProblemConfig(t)
	errorx.SetProblemBaseURI("https://errors.example.com/")

	rec := httptest.NewRecorder()
	appErr := errorx.New(errorx.ErrNotFound, "no rows").WithDetails("user 42 does not exist")

	if err := errorx.WriteProblem(rec, appErr, "/api/v1/users/42"); err != nil {
		t.Fatalf("WriteProblem: %v", err)
	}

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if got := rec.Header().Get("Content-Type"); got != errorx.ProblemMediaType {
		t.Errorf("content-type = %q, want %q", got, errorx.ProblemMediaType)
	}

	var p errorx.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if p.Type != "https://errors.example.com/not-found" {
		t.Errorf("type = %q", p.Type)
	}
	if p.Status != http.StatusNotFound {
		t.Errorf("body status = %d, want %d", p.Status, http.StatusNotFound)
	}
	if p.Instance != "/api/v1/users/42" {
		t.Errorf("instance = %q", p.Instance)
	}
	if p.Detail != "user 42 does not exist" {
		t.Errorf("detail = %q", p.Detail)
	}
}

// An error that never passed through errorx has not been vetted for what it
// exposes, so its text must not reach the client.
func TestWriteProblemHidesPlainErrorText(t *testing.T) {
	resetProblemConfig(t)

	rec := httptest.NewRecorder()
	err := errors.New("dial tcp 10.0.0.7:5432: connection refused")

	if writeErr := errorx.WriteProblem(rec, err, "/api/v1/users"); writeErr != nil {
		t.Fatalf("WriteProblem: %v", writeErr)
	}

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	body := rec.Body.String()
	if strings.Contains(body, "10.0.0.7") || strings.Contains(body, "connection refused") {
		t.Errorf("response leaked the raw error: %s", body)
	}
	if !strings.Contains(body, errorx.ErrInternal) {
		t.Errorf("response is missing the internal code: %s", body)
	}
}

func TestWriteProblemFindsWrappedAppError(t *testing.T) {
	resetProblemConfig(t)

	rec := httptest.NewRecorder()
	wrapped := errorx.Wrap(errorx.New(errorx.ErrNotFound, "no rows"), errorx.ErrServiceNotFound, "lookup failed")

	if err := errorx.WriteProblem(rec, wrapped, ""); err != nil {
		t.Fatalf("WriteProblem: %v", err)
	}
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestWriteProblemOnNilError(t *testing.T) {
	resetProblemConfig(t)

	rec := httptest.NewRecorder()
	if err := errorx.WriteProblem(rec, nil, "/x"); err != nil {
		t.Fatalf("WriteProblem: %v", err)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

func TestWriteProblemCarriesValidationFailures(t *testing.T) {
	resetProblemConfig(t)

	rec := httptest.NewRecorder()
	err := errorx.NewValidation().
		Add("email", errorx.ErrValidation, "must be an email address").
		Err()

	if writeErr := errorx.WriteProblem(rec, err, "/api/v1/signup"); writeErr != nil {
		t.Fatalf("WriteProblem: %v", writeErr)
	}

	var p errorx.Problem
	if decodeErr := json.Unmarshal(rec.Body.Bytes(), &p); decodeErr != nil {
		t.Fatalf("decode body: %v", decodeErr)
	}
	if len(p.Validation) != 1 {
		t.Fatalf("validation length = %d, want 1", len(p.Validation))
	}
	if p.Validation[0].Field != "email" {
		t.Errorf("field = %q, want %q", p.Validation[0].Field, "email")
	}
}

func TestSetProblemLanguageChangesTitle(t *testing.T) {
	resetProblemConfig(t)

	appErr := errorx.New(errorx.ErrNotFound, "internal")
	appErr.UserMsg = ""
	english := appErr.Problem("").Title

	errorx.SetProblemLanguage("uz")
	uzbek := appErr.Problem("").Title

	if english == "" || uzbek == "" {
		t.Fatal("both titles should be non-empty")
	}
	if english == uzbek {
		t.Errorf("title did not change with the language: %q", uzbek)
	}
}
