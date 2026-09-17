package errorx_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/bakhod1r/errorx"
)

// A successful response carries the resource itself, with no envelope.
func ExampleWriteOK() {
	rec := httptest.NewRecorder()

	_ = errorx.WriteOK(rec, map[string]any{"id": 42, "email": "a@example.com"})

	fmt.Println(rec.Code)
	fmt.Println(rec.Header().Get("Content-Type"))
	fmt.Println(rec.Body.String())
	// Output:
	// 200
	// application/json; charset=utf-8
	// {"email":"a@example.com","id":42}
}

// A failure carries RFC 9457 problem details, and nothing internal.
func ExampleWriteProblem() {
	errorx.SetProblemBaseURI("https://errors.example.com/")
	defer errorx.SetProblemBaseURI("")

	appErr := errorx.New(errorx.ErrNotFound, "pg: no rows in result set").
		WithField("user_id", 42).
		WithDetails("user 42 does not exist")

	rec := httptest.NewRecorder()
	_ = errorx.WriteProblem(rec, appErr, "/api/v1/users/42")

	fmt.Println(rec.Code)
	fmt.Println(rec.Header().Get("Content-Type"))
	fmt.Println(rec.Body.String())
	// Output:
	// 404
	// application/problem+json
	// {"type":"https://errors.example.com/not-found","title":"Not found","status":404,"detail":"user 42 does not exist","instance":"/api/v1/users/42","code":"NOT_FOUND","numeric_code":1012}
}

// A handler's exit is one line, and it cannot send both a body and an error.
func ExampleWriteResult() {
	handler := func(w http.ResponseWriter, r *http.Request) {
		user, err := map[string]any{"id": 42}, error(nil)
		_ = errorx.WriteResult(w, http.StatusOK, user, err, r.URL.Path)
	}

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodGet, "/api/v1/users/42", nil))

	fmt.Println(rec.Code, rec.Body.String())
	// Output:
	// 200 {"id":42}
}
