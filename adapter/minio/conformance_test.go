package minio

import (
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"

	miniogo "github.com/minio/minio-go/v7"
)

// minio's HandleError takes no resource argument, so it is adapted to the
// shared signature here rather than changing a published API.
func handle(err error, _ string, extra map[string]any) *errorx.AppError {
	return HandleError(err, extra)
}

// The minio adapter predates the shared Spec, so it runs the same conformance
// suite the newer adapters do — including the check that server text stays out
// of the client-facing Details, which for object storage means bucket names and
// object keys.
func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:          handle,
		UnknownErr:      errors.New("something minio-go never returns"),
		FallbackCode:    errorx.ErrRepoDatabase,
		SkipSourceCheck: true,
		Cases: []adaptertest.Case{
			{
				Name:          "no such key",
				Err:           miniogo.ErrorResponse{Code: "NoSuchKey", Message: "The specified key does not exist."},
				WantCode:      errorx.ErrRepoNotFound,
				WantRetryable: false,
			},
			{
				Name:          "no such bucket",
				Err:           miniogo.ErrorResponse{Code: "NoSuchBucket", Message: "The specified bucket does not exist."},
				WantCode:      errorx.ErrRepoNotFound,
				WantRetryable: false,
			},
		},
	})
}

// An object-storage message names the bucket and the object key, which together
// describe the storage layout to anyone reading a response body.
func TestObjectNamesStayInternal(t *testing.T) {
	const msg = "The specified key does not exist: backups/customers-2026.csv"

	appErr := handle(miniogo.ErrorResponse{Code: "NoSuchKey", Message: msg}, "", nil)

	if appErr.Details == msg {
		t.Errorf("Details echoes the server message verbatim: %q", appErr.Details)
	}
	if got := appErr.Fields["driver_error"]; got != msg {
		t.Errorf("driver_error = %v, want the server message kept internally", got)
	}
}
