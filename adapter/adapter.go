// Package adapter holds the machinery every driver adapter under ./adapter
// shares: classify the driver's error into an errorx code, then build the
// AppError the same way every time.
//
// An adapter supplies a [Spec] — what the resource field is called, an ordered
// list of classifiers, and the fallback for errors none of them recognize — and
// [Spec.Handle] does the rest:
//
//	var spec = adapter.Spec{
//		ResourceKey: "topic",
//		Classify:    []adapter.ClassifyFunc{classifyProtocol, classifyNet},
//		Fallback: adapter.Classification{
//			Code:    errorx.ErrExtEventBusPublishFailed,
//			Message: "kafka operation failed",
//		},
//	}
//
//	func HandleError(err error, topic string, extra map[string]any) *errorx.AppError {
//		return spec.Handle(err, topic, extra)
//	}
//
// Classifiers should inspect typed errors — a driver's own error type, an
// errors.As target, a protocol code — not the text of err.Error(). Message text
// is not part of a driver's compatibility promise and changes between releases.
package adapter

import (
	"github.com/bakhod1r/errorx"
)

// Classification is the verdict a classifier reaches about a driver error: the
// errorx code it maps to, plus the context worth attaching.
type Classification struct {
	// Code is the errorx code, e.g. errorx.ErrRepoSerialization. Required.
	Code string
	// Message is the internal developer message. It ends up in AppError.Message,
	// which is never serialized to clients.
	Message string
	// Details is a human-readable explanation of what went wrong. It IS
	// serialized to clients, so it must never carry driver text: a MySQL
	// duplicate-key message quotes the offending value, and an auth failure
	// quotes the user name. Write a fixed sentence here and let the driver's
	// own words go into Fields, which is not serialized.
	Details string
	// Fields are classification-specific fields, e.g. {"error_type": "timeout"}.
	// They are copied, never retained.
	Fields map[string]any
}

// ClassifyFunc inspects a driver error and reports how to classify it. Return
// ok=false to decline, and the next classifier in the list gets a turn.
type ClassifyFunc func(err error) (c Classification, ok bool)

// Spec describes how one adapter turns its driver's errors into an AppError.
type Spec struct {
	// ResourceKey names the field the resource argument is stored under:
	// "key" for a cache, "table" for a database, "topic" for a broker.
	// Empty means the resource argument is dropped.
	ResourceKey string
	// Classify is consulted in order; the first classifier that returns ok wins.
	Classify []ClassifyFunc
	// Fallback classifies any error no classifier claimed. Its Code is required.
	Fallback Classification
}

// Handle converts a driver error into an *errorx.AppError, or returns nil if
// err is nil. The original error stays wrapped, so errors.Is and errors.As
// still reach the driver's own sentinels.
//
// extra is merged last and wins over the classification's own fields, so a
// caller can always override what the adapter guessed.
func (s Spec) Handle(err error, resource string, extra map[string]any) *errorx.AppError {
	if err == nil {
		return nil
	}

	c := s.classify(err)

	appErr := errorx.Wrap(err, c.Code, c.Message)
	// skip=2 walks past Handle and past the adapter's own HandleError wrapper,
	// landing on the repository method that made the call. Those two frames are
	// noise to whoever reads the log; the third one is the answer.
	appErr = errorx.AutoSourceSkip(appErr, 2)

	if c.Details != "" {
		_ = appErr.WithDetails(c.Details)
	}
	if s.ResourceKey != "" && resource != "" {
		_ = appErr.WithField(s.ResourceKey, resource)
	}
	for k, v := range c.Fields {
		_ = appErr.WithField(k, v)
	}
	for k, v := range extra {
		_ = appErr.WithField(k, v)
	}

	return appErr
}

// classify runs the classifier chain and falls back when nothing matches.
func (s Spec) classify(err error) Classification {
	for _, fn := range s.Classify {
		if c, ok := fn(err); ok {
			if c.Code == "" {
				// A classifier claiming an error without naming a code is a bug
				// in the adapter. Treating it as unmatched keeps the AppError
				// well-formed instead of emitting an empty code.
				continue
			}
			return c
		}
	}

	// Nothing recognized the error, so the driver's own text is the only
	// description there is. It goes into a field rather than into Details,
	// because Details reaches clients and driver text routinely quotes the
	// values that caused the failure.
	c := s.Fallback
	c.Fields = withDriverError(c.Fields, err)
	return c
}

// DriverErrorField is the field an unclassified driver error's text is stored
// under. It is in Fields, which AppError does not serialize.
const DriverErrorField = "driver_error"

// withDriverError returns fields with the driver's text added, without
// mutating the caller's map — a Classification is usually a package-level
// value shared by every call.
func withDriverError(fields map[string]any, err error) map[string]any {
	out := make(map[string]any, len(fields)+1)
	for k, v := range fields {
		out[k] = v
	}
	out[DriverErrorField] = err.Error()
	return out
}

// Match builds a ClassifyFunc from a predicate and a fixed classification. It
// covers the common shape where recognizing the error and describing it are
// two separate, stateless steps.
func Match(pred func(error) bool, c Classification) ClassifyFunc {
	return func(err error) (Classification, bool) {
		if pred(err) {
			return c, true
		}
		return Classification{}, false
	}
}
