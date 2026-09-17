// Package firebase converts Firebase Cloud Messaging failures into an errorx.AppError.
package firebase

import (
	"github.com/bakhod1r/errorx"
	"strings"
)

// HandleError converts Firebase/FCM errors to errorx.AppError.
func HandleError(err error, extraFields map[string]any) *errorx.AppError {
	if err == nil {
		return nil
	}

	errMsg := err.Error()
	var appErr *errorx.AppError

	switch {
	case strings.Contains(errMsg, "registration-token-not-registered") ||
		strings.Contains(errMsg, "invalid-registration-token"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtFirebaseInvalidToken, ""))

	case strings.Contains(errMsg, "quota-exceeded") ||
		strings.Contains(errMsg, "message-rate-exceeded"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtFirebaseQuotaExceeded, ""))

	case strings.Contains(errMsg, "unavailable") ||
		strings.Contains(errMsg, "internal-error") ||
		strings.Contains(errMsg, "timeout") ||
		strings.Contains(errMsg, "deadline"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtFirebaseUnavailable, ""))

	default:
		appErr = errorx.AutoSource(errorx.Wrap(err, errorx.ErrExtFirebaseSendFailed, ""))
	}

	for k, v := range extraFields {
		_ = appErr.WithField(k, v)
	}
	return appErr
}
