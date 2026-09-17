package errorx

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
)

// JSONMediaType is the media type for successful JSON responses. Errors use
// ProblemMediaType instead.
const JSONMediaType = "application/json; charset=utf-8"

// WriteJSON writes a successful JSON response with the given status.
//
// The payload is written as-is, with no envelope. A wrapper such as
// {"data": ...} is a convention, not a standard, and it forces every client to
// unwrap one level before it reaches the resource it asked for; the error path
// already has a real standard in RFC 9457, which WriteProblem implements.
//
// The body is marshaled before any header is written, so a payload that cannot
// be encoded returns an error while the response is still untouched and the
// caller can still fall back to WriteProblem.
//
// A nil payload writes 204 No Content regardless of the status passed, since a
// JSON body of "null" tells a client nothing. A nil pointer counts as nil here:
// a handler returning (*User)(nil) meant "nothing", and encoding/json would
// otherwise have written "null" with a 200.
//
// A nil slice or map is the opposite case — it means "none", not "nothing" — so
// it is written as [] or {} rather than null, and a client can iterate the
// result without a null check.
func WriteJSON(w http.ResponseWriter, status int, payload any) error {
	payload, empty := normalizePayload(payload)
	if empty {
		WriteNoContent(w)
		return nil
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	header := w.Header()
	header.Set("Content-Type", JSONMediaType)
	// The body is JSON from this package's own encoder, but it carries values
	// the client supplied; nosniff stops a browser from re-typing it as HTML.
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, writeErr := w.Write(body)
	return writeErr
}

// normalizePayload reports whether a payload is empty, and rewrites the nil
// collections that JSON would otherwise render as null.
func normalizePayload(payload any) (any, bool) {
	if payload == nil {
		return nil, true
	}

	value := reflect.ValueOf(payload)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface:
		return payload, value.IsNil()
	case reflect.Slice:
		if value.IsNil() {
			return []any{}, false
		}
	case reflect.Map:
		if value.IsNil() {
			return map[string]any{}, false
		}
	}
	return payload, false
}

// WriteOK writes payload with 200 OK.
func WriteOK(w http.ResponseWriter, payload any) error {
	return WriteJSON(w, http.StatusOK, payload)
}

// WriteCreated writes payload with 201 Created.
//
// location is the URI of the newly created resource, sent in the Location
// header as RFC 9110 §10.2.2 requires; pass "" to omit it.
func WriteCreated(w http.ResponseWriter, location string, payload any) error {
	if location != "" {
		w.Header().Set("Location", location)
	}
	return WriteJSON(w, http.StatusCreated, payload)
}

// WriteNoContent writes 204 No Content, for a request that succeeded and has
// nothing to return — a delete, or an update whose result the client already
// has.
func WriteNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// WriteResult writes one or the other: the problem details for err if it is
// non-nil, otherwise payload with the given success status.
//
// It exists so a handler's exit is a single line that cannot accidentally send
// both a body and an error, or neither.
//
//	return errorx.WriteResult(w, http.StatusOK, user, err, r.URL.Path)
func WriteResult(w http.ResponseWriter, status int, payload any, err error, instance string) error {
	if err != nil {
		return WriteProblem(w, err, instance)
	}
	return WriteJSON(w, status, payload)
}

// WriteResultCtx is WriteResult with the request's context, so the error path
// is localized and carries the request ID. See WriteProblemCtx.
func WriteResultCtx(ctx context.Context, w http.ResponseWriter, status int, payload any, err error, instance string) error {
	if err != nil {
		return WriteProblemCtx(ctx, w, err, instance)
	}
	return WriteJSON(w, status, payload)
}

// WriteResultRequest is WriteResult with the context, instance, and language
// read off the request. It is the shortest correct exit a handler has:
//
//	user, err := svc.Get(r.Context(), id)
//	return errorx.WriteResultRequest(w, r, http.StatusOK, user, err)
func WriteResultRequest(w http.ResponseWriter, r *http.Request, status int, payload any, err error) error {
	if err != nil {
		return WriteProblemRequest(w, r, err)
	}
	return WriteJSON(w, status, payload)
}
