package errorx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The developer message may name a table, a host, or a driver failure. Crossing
// a layer boundary must not copy it into Details, which is what the client
// reads as the problem's detail.
func TestLayerMappingDoesNotLeakTheDeveloperMessage(t *testing.T) {
	const internal = "select * from users: dial tcp 10.0.0.5:5432: connection refused"

	tests := []struct {
		name   string
		mapped func() *AppError
	}{
		{
			name: "repository to handler",
			mapped: func() *AppError {
				return MapServiceToHandlerError(NewRepoError(ErrRepoConnection, internal))
			},
		},
		{
			name: "infrastructure to handler",
			mapped: func() *AppError {
				return MapServiceToHandlerError(NewInfraError(ErrInfraConnection, internal))
			},
		},
		{
			name: "infrastructure to service",
			mapped: func() *AppError {
				return MapInfraToServiceError(NewInfraError(ErrInfraNotFound, internal))
			},
		},
		{
			name: "infrastructure to application",
			mapped: func() *AppError {
				return MapToApplicationError(NewInfraError(ErrInfraConflict, internal))
			},
		},
		{
			name: "repository to service",
			mapped: func() *AppError {
				return MapRepoToServiceError(NewRepoError(ErrRepoNotFound, internal))
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mapped := test.mapped()
			if mapped == nil {
				t.Fatal("mapping returned nil")
			}

			if strings.Contains(mapped.Details, "10.0.0.5") {
				t.Fatalf("Details = %q, want no internal detail", mapped.Details)
			}

			body, err := json.Marshal(mapped.Problem("/v1/orders"))
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if strings.Contains(string(body), "10.0.0.5") {
				t.Fatalf("problem document leaked the developer message: %s", body)
			}

			// The detail is still there for whoever is debugging, one Unwrap away.
			if !strings.Contains(mapped.Error(), internal) {
				t.Fatalf("Error() = %q, want the internal detail kept for logs", mapped.Error())
			}
		})
	}
}

// Handler codes with no registered message used to fall back to whatever
// developer message they were constructed with, which put that string in the
// problem's title.
func TestHandlerCodesHaveUserMessages(t *testing.T) {
	codes := []string{
		ErrHandlerBadRequest, ErrHandlerUnauthorized, ErrHandlerForbidden,
		ErrHandlerNotFound, ErrHandlerMethodNotAllowed, ErrHandlerConflict,
		ErrHandlerTooManyRequests, ErrHandlerNotImplemented,
		ErrHandlerServiceUnavailable, ErrHandlerInternal, ErrHandlerUnknown,
	}

	const internal = "user repo: column tenant_id does not exist"
	for _, code := range codes {
		t.Run(code, func(t *testing.T) {
			problem := New(code, internal).Problem("")
			if strings.Contains(problem.Title, "tenant_id") {
				t.Fatalf("Title = %q, want a registered message, not the developer message", problem.Title)
			}
		})
	}
}

// A caller may hold, log, or re-map the error it passed in, possibly from
// another goroutine. Mapping it must not reach back into it.
func TestMapServiceToHandlerErrorDoesNotMutateItsInput(t *testing.T) {
	SetHTTPStatus("TEST_STATUS_DISAGREEMENT", http.StatusTeapot)
	defer RemoveError("TEST_STATUS_DISAGREEMENT")

	original := New("TEST_STATUS_DISAGREEMENT", "boom")
	original.HTTPStatus = http.StatusInternalServerError

	mapped := MapServiceToHandlerError(original)

	if original.HTTPStatus != http.StatusInternalServerError {
		t.Fatalf("the input's HTTPStatus changed to %d", original.HTTPStatus)
	}
	if mapped.HTTPStatus != http.StatusTeapot {
		t.Fatalf("mapped.HTTPStatus = %d, want the registered %d", mapped.HTTPStatus, http.StatusTeapot)
	}
	if mapped == original {
		t.Fatal("a mapping that changes the status must return a copy")
	}
}

func TestWriteJSONNilHandling(t *testing.T) {
	type user struct {
		ID string `json:"id"`
	}

	t.Run("a nil pointer is no content, not null", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		var payload *user
		if err := WriteJSON(recorder, http.StatusOK, payload); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", recorder.Code)
		}
		if body := recorder.Body.String(); body != "" {
			t.Fatalf("body = %q, want it empty", body)
		}
	})

	t.Run("a nil slice is an empty list", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		var payload []user
		if err := WriteJSON(recorder, http.StatusOK, payload); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		if body := recorder.Body.String(); body != "[]" {
			t.Fatalf("body = %q, want []", body)
		}
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", recorder.Code)
		}
	})

	t.Run("a nil map is an empty object", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		var payload map[string]string
		if err := WriteJSON(recorder, http.StatusOK, payload); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		if body := recorder.Body.String(); body != "{}" {
			t.Fatalf("body = %q, want {}", body)
		}
	})

	t.Run("a real payload is untouched", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		if err := WriteJSON(recorder, http.StatusOK, user{ID: "u-1"}); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		if body := recorder.Body.String(); body != `{"id":"u-1"}` {
			t.Fatalf("body = %q", body)
		}
		if got := recorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
		}
	})
}
