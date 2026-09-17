package redis

import (
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"

	goredis "github.com/redis/go-redis/v9"
)

// The redis adapter predates the shared Spec, so it runs the same conformance
// suite the newer adapters do. The check that matters most here is that server
// text stays out of the client-facing Details: Redis errors quote keys, and a
// WRONGPASS quotes credentials.
func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:          HandleError,
		ResourceKey:     "key",
		UnknownErr:      errors.New("ERR something go-redis never returns"),
		FallbackCode:    errorx.ErrRepoDatabase,
		SkipSourceCheck: true,
		Cases: []adaptertest.Case{
			{
				Name:          "nil reply",
				Err:           goredis.Nil,
				WantCode:      errorx.ErrRepoNotFound,
				WantRetryable: false,
			},
			{
				Name:          "timeout",
				Err:           errors.New("i/o timeout"),
				WantCode:      errorx.ErrRepoTimeout,
				WantRetryable: true,
			},
			{
				Name:          "connection refused",
				Err:           errors.New("dial tcp: connection refused"),
				WantCode:      errorx.ErrRepoConnection,
				WantRetryable: true,
			},
		},
	})
}

// A WRONGPASS message contains the credentials that were rejected.
func TestAuthTextStaysInternal(t *testing.T) {
	const msg = "WRONGPASS invalid username-password pair for user 'app'"

	appErr := HandleError(errors.New(msg), "session:1", nil)

	if appErr.Details == msg {
		t.Errorf("Details echoes the server message verbatim: %q", appErr.Details)
	}
}
