package errorx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteResultCtx(t *testing.T) {
	type user struct {
		ID string `json:"id"`
	}

	t.Run("no error writes the payload", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		err := WriteResultCtx(context.Background(), recorder, http.StatusOK, user{ID: "u-1"}, nil, "/v1/users/u-1")
		if err != nil {
			t.Fatalf("WriteResultCtx: %v", err)
		}
		if body := recorder.Body.String(); body != `{"id":"u-1"}` {
			t.Fatalf("body = %q", body)
		}
	})

	t.Run("an error writes the problem, localized and correlated", func(t *testing.T) {
		ctx := WithLanguage(context.Background(), "ru")
		ctx = context.WithValue(ctx, ContextKeyRequestID, "req-9")

		recorder := httptest.NewRecorder()
		writeErr := WriteResultCtx(ctx, recorder, http.StatusOK, user{ID: "u-1"}, New(ErrNotFound, ""), "/v1/users/u-1")
		if writeErr != nil {
			t.Fatalf("WriteResultCtx: %v", writeErr)
		}
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", recorder.Code)
		}

		var problem Problem
		if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if problem.Title != "Запрашиваемый ресурс не найден." {
			t.Fatalf("Title = %q, want the Russian message", problem.Title)
		}
		if problem.Extensions["request_id"] != "req-9" {
			t.Fatalf("request_id = %v, want it echoed", problem.Extensions["request_id"])
		}
	})
}

func TestWriteResultRequest(t *testing.T) {
	type user struct {
		ID string `json:"id"`
	}

	t.Run("no error writes the payload", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "/v1/users/u-1", nil)
		recorder := httptest.NewRecorder()

		if err := WriteResultRequest(recorder, request, http.StatusOK, user{ID: "u-1"}, nil); err != nil {
			t.Fatalf("WriteResultRequest: %v", err)
		}
		if body := recorder.Body.String(); body != `{"id":"u-1"}` {
			t.Fatalf("body = %q", body)
		}
	})

	t.Run("an error takes the instance and language from the request", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "/v1/users/u-1", nil)
		request.Header.Set("Accept-Language", "uz")
		recorder := httptest.NewRecorder()

		if err := WriteResultRequest(recorder, request, http.StatusOK, user{ID: "u-1"}, New(ErrNotFound, "")); err != nil {
			t.Fatalf("WriteResultRequest: %v", err)
		}

		var problem Problem
		if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if problem.Instance != "/v1/users/u-1" {
			t.Fatalf("Instance = %q", problem.Instance)
		}
		if problem.Title != "So'ralgan resurs topilmadi." {
			t.Fatalf("Title = %q, want the Uzbek message", problem.Title)
		}
	})

	t.Run("a context language wins over the header", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "/v1/users/u-1", nil)
		request.Header.Set("Accept-Language", "uz")
		request = request.WithContext(WithLanguage(request.Context(), "ru"))
		recorder := httptest.NewRecorder()

		if err := WriteProblemRequest(recorder, request, New(ErrNotFound, "")); err != nil {
			t.Fatalf("WriteProblemRequest: %v", err)
		}

		var problem Problem
		if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if problem.Title != "Запрашиваемый ресурс не найден." {
			t.Fatalf("Title = %q, want the context's Russian to win", problem.Title)
		}
	})
}

func TestProblemCtxOnNilError(t *testing.T) {
	problem := (*AppError)(nil).ProblemCtx(context.Background(), "/v1/users/7")
	if problem.Status != http.StatusInternalServerError {
		t.Fatalf("Status = %d, want 500", problem.Status)
	}
	if problem.Type != "about:blank" {
		t.Fatalf("Type = %q, want about:blank", problem.Type)
	}
}

func TestProblemMarshalRejectsAnUnencodableExtension(t *testing.T) {
	problem := New(ErrHandlerInternal, "").Problem("").
		WithExtension("channel", make(chan int))

	if _, err := json.Marshal(problem); err == nil {
		t.Fatal("marshaling an unencodable extension should fail")
	} else if !strings.Contains(err.Error(), "channel") {
		t.Fatalf("error = %v, want it to name the offending member", err)
	}
}

func TestProblemUnmarshalRejectsMalformedJSON(t *testing.T) {
	var problem Problem
	if err := json.Unmarshal([]byte(`{"status": "not a number"}`), &problem); err == nil {
		t.Fatal("a malformed problem should not unmarshal")
	}
}

func TestProblemWithExtensionKeepsTheOriginalUntouched(t *testing.T) {
	original := New(ErrHandlerInternal, "").Problem("").WithExtension("a", 1)
	derived := original.WithExtension("b", 2)

	if _, leaked := original.Extensions["b"]; leaked {
		t.Fatal("WithExtension must not write through to the value it was called on")
	}
	if derived.Extensions["a"] != 1 || derived.Extensions["b"] != 2 {
		t.Fatalf("Extensions = %v, want both members", derived.Extensions)
	}
}

func TestCloneCopiesEveryOwnedValue(t *testing.T) {
	if (*AppError)(nil).clone() != nil {
		t.Fatal("cloning nil should yield nil")
	}

	original := New(ErrHandlerConflict, "boom").
		WithField("tenant", "acme").
		WithExtension("hint", "retry later")
	original.Validation = []FieldError{{Field: "name", Code: ErrValidation, Message: "required"}}

	copied := original.clone()
	copied.Fields["tenant"] = "other"
	copied.Extensions["hint"] = "changed"
	copied.Validation[0].Field = "renamed"
	copied.Stack = nil

	if original.Fields["tenant"] != "acme" {
		t.Fatalf("Fields leaked: %v", original.Fields)
	}
	if original.Extensions["hint"] != "retry later" {
		t.Fatalf("Extensions leaked: %v", original.Extensions)
	}
	if original.Validation[0].Field != "name" {
		t.Fatalf("Validation leaked: %v", original.Validation)
	}
	if len(original.Stack) == 0 {
		t.Fatal("Stack leaked")
	}
}

func TestWithRetryAfterAndReservedExtensionAreIgnoredWhereTheyMustBe(t *testing.T) {
	err := New(ErrHandlerTooManyRequests, "").WithExtension("status", 200)
	if _, taken := err.Extensions["status"]; taken {
		t.Fatal("a reserved key must not be stored")
	}

	if got := New(ErrHandlerNotFound, "").WithRetryAfter(0).RetryAfter; got != 0 {
		t.Fatalf("RetryAfter = %v, want it left unset", got)
	}
}
