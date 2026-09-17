package errorx_test

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
)

type user struct {
	ID    int    `json:"id"`
	Email string `json:"email"`
}

func TestWriteJSONWritesPayloadUnwrapped(t *testing.T) {
	rec := httptest.NewRecorder()

	if err := errorx.WriteOK(rec, user{ID: 42, Email: "a@example.com"}); err != nil {
		t.Fatalf("WriteOK: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != errorx.JSONMediaType {
		t.Errorf("content-type = %q, want %q", got, errorx.JSONMediaType)
	}

	var got user
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if got.ID != 42 || got.Email != "a@example.com" {
		t.Errorf("payload = %+v, want the user as written", got)
	}
	if strings.Contains(rec.Body.String(), `"data"`) {
		t.Errorf("payload was wrapped in an envelope: %s", rec.Body.String())
	}
}

func TestWriteCreatedSetsLocation(t *testing.T) {
	rec := httptest.NewRecorder()

	if err := errorx.WriteCreated(rec, "/api/v1/users/42", user{ID: 42}); err != nil {
		t.Fatalf("WriteCreated: %v", err)
	}

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if got := rec.Header().Get("Location"); got != "/api/v1/users/42" {
		t.Errorf("location = %q, want the resource URI", got)
	}
}

func TestWriteCreatedOmitsEmptyLocation(t *testing.T) {
	rec := httptest.NewRecorder()

	if err := errorx.WriteCreated(rec, "", user{ID: 42}); err != nil {
		t.Fatalf("WriteCreated: %v", err)
	}
	if got := rec.Header().Get("Location"); got != "" {
		t.Errorf("location = %q, want it omitted", got)
	}
}

func TestWriteNoContentSendsNoBody(t *testing.T) {
	rec := httptest.NewRecorder()

	errorx.WriteNoContent(rec)

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("204 carried a body: %s", rec.Body.String())
	}
}

// "null" is a body that tells a client nothing, so a nil payload becomes 204.
func TestWriteJSONNilPayloadBecomesNoContent(t *testing.T) {
	rec := httptest.NewRecorder()

	if err := errorx.WriteJSON(rec, http.StatusOK, nil); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}

	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %s, want empty", rec.Body.String())
	}
}

// A payload that cannot be encoded must leave the response untouched, so the
// handler can still fall back to an error response.
func TestWriteJSONLeavesResponseUntouchedOnMarshalFailure(t *testing.T) {
	rec := httptest.NewRecorder()

	err := errorx.WriteJSON(rec, http.StatusOK, map[string]any{"x": math.Inf(1)})
	if err == nil {
		t.Fatal("expected a marshal error")
	}
	if rec.Body.Len() != 0 {
		t.Errorf("a partial body was written: %s", rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "" {
		t.Errorf("content-type was set despite the failure: %q", got)
	}
}

func TestWriteResultPicksTheSuccessPath(t *testing.T) {
	rec := httptest.NewRecorder()

	if err := errorx.WriteResult(rec, http.StatusOK, user{ID: 42}, nil, "/api/v1/users/42"); err != nil {
		t.Fatalf("WriteResult: %v", err)
	}

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != errorx.JSONMediaType {
		t.Errorf("content-type = %q, want %q", got, errorx.JSONMediaType)
	}
}

func TestWriteResultPicksTheProblemPath(t *testing.T) {
	rec := httptest.NewRecorder()
	appErr := errorx.New(errorx.ErrNotFound, "no rows")

	if err := errorx.WriteResult(rec, http.StatusOK, user{ID: 42}, appErr, "/api/v1/users/42"); err != nil {
		t.Fatalf("WriteResult: %v", err)
	}

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if got := rec.Header().Get("Content-Type"); got != errorx.ProblemMediaType {
		t.Errorf("content-type = %q, want %q", got, errorx.ProblemMediaType)
	}
	if strings.Contains(rec.Body.String(), `"id"`) {
		t.Errorf("the success payload was sent alongside the error: %s", rec.Body.String())
	}
}

func TestWriteResultOnPlainError(t *testing.T) {
	rec := httptest.NewRecorder()

	if err := errorx.WriteResult(rec, http.StatusOK, nil, errors.New("boom"), ""); err != nil {
		t.Fatalf("WriteResult: %v", err)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}
