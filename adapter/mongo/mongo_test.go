package mongo_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
	mongox "github.com/bakhod1r/errorx/adapter/mongo"

	mongodriver "go.mongodb.org/mongo-driver/v2/mongo"
)

// cmdErr builds the server error shape the driver returns for command failures.
func cmdErr(code int32, name, msg string, labels ...string) mongodriver.CommandError {
	return mongodriver.CommandError{Code: code, Name: name, Message: msg, Labels: labels}
}

// writeErr builds the shape returned by the write operations, which nests the
// code one level deeper than a command error does.
func writeErr(code int, msg string, labels ...string) mongodriver.WriteException {
	return mongodriver.WriteException{
		WriteErrors: mongodriver.WriteErrors{{Code: code, Message: msg}},
		Labels:      labels,
	}
}

func TestConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       mongox.HandleError,
		ResourceKey:  "collection",
		UnknownErr:   errors.New("something the driver never returns"),
		FallbackCode: errorx.ErrRepoUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "no documents",
				Err:           mongodriver.ErrNoDocuments,
				WantCode:      errorx.ErrRepoNotFound,
				WantRetryable: false,
			},
			{
				Name:          "duplicate key",
				Err:           writeErr(11000, "E11000 duplicate key error"),
				WantCode:      errorx.ErrRepoAlreadyExists,
				WantRetryable: false,
			},
			{
				Name:          "document validation failed",
				Err:           writeErr(121, "Document failed validation"),
				WantCode:      errorx.ErrRepoConstraint,
				WantRetryable: false,
			},
			{
				Name:          "write conflict",
				Err:           writeErr(112, "WriteConflict"),
				WantCode:      errorx.ErrRepoSerialization,
				WantRetryable: true,
			},
			{
				Name:          "primary stepped down",
				Err:           cmdErr(189, "PrimarySteppedDown", "primary stepped down"),
				WantCode:      errorx.ErrRepoUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "not writable primary",
				Err:           cmdErr(10107, "NotWritablePrimary", "not master"),
				WantCode:      errorx.ErrRepoUnavailable,
				WantRetryable: true,
			},
			{
				Name:          "max time expired",
				Err:           cmdErr(50, "MaxTimeMSExpired", "operation exceeded time limit"),
				WantCode:      errorx.ErrRepoTimeout,
				WantRetryable: true,
			},
			{
				Name:          "unauthorized",
				Err:           cmdErr(13, "Unauthorized", "not authorized on db"),
				WantCode:      errorx.ErrRepoUnauthorized,
				WantRetryable: false,
			},
			{
				Name:          "out of disk space",
				Err:           cmdErr(14031, "OutOfDiskSpace", "no space left"),
				WantCode:      errorx.ErrRepoQuotaExceeded,
				WantRetryable: false,
			},
		},
	})
}

// A write conflict used to land on the transaction code, which is not
// retryable — so the one Mongo failure that a plain retry fixes was treated as
// permanent.
func TestWriteConflictIsRetryable(t *testing.T) {
	err := writeErr(112, "WriteConflict")

	if !mongox.IsSerializationFailure(err) {
		t.Error("IsSerializationFailure = false")
	}
	if !mongox.IsRetryable(err) {
		t.Error("IsRetryable(WriteConflict) = false; the same write usually succeeds on the retry")
	}
}

// The label is the server saying "redo this". It has to outrank whatever
// incidental code aborted the transaction, or a retryable failure is filed as
// a permanent one.
func TestTransientTransactionLabelWinsOverCode(t *testing.T) {
	// Code 11000 alone is a permanent duplicate-key failure. Inside an aborted
	// transaction the server labels it transient, and then it is not.
	err := writeErr(11000, "E11000 duplicate key error", "TransientTransactionError")

	appErr := mongox.HandleError(err, "users", nil)
	if appErr.Type != errorx.ErrRepoSerialization {
		t.Errorf("code = %q, want %q: the label must outrank the numeric code",
			appErr.Type, errorx.ErrRepoSerialization)
	}
	if !appErr.IsRetryable() {
		t.Error("IsRetryable = false despite the TransientTransactionError label")
	}
	if got := appErr.Fields["mongo_label"]; got != "TransientTransactionError" {
		t.Errorf("mongo_label = %v, want the label that decided the classification", got)
	}
}

func TestRetryableWriteLabel(t *testing.T) {
	err := cmdErr(91, "ShutdownInProgress", "shutting down", "RetryableWriteError")

	if !mongox.IsRetryable(err) {
		t.Error("IsRetryable = false despite the RetryableWriteError label")
	}
}

func TestDuplicateKeyPredicate(t *testing.T) {
	if !mongox.IsDuplicateKey(writeErr(11000, "duplicate")) {
		t.Error("IsDuplicateKey(11000) = false")
	}
	if mongox.IsDuplicateKey(writeErr(121, "validation")) {
		t.Error("IsDuplicateKey(121) = true")
	}
	if mongox.IsDuplicateKey(nil) {
		t.Error("IsDuplicateKey(nil) = true")
	}
}

func TestNotFoundPredicate(t *testing.T) {
	if !mongox.IsNotFound(mongodriver.ErrNoDocuments) {
		t.Error("IsNotFound(ErrNoDocuments) = false")
	}
	if mongox.IsRetryable(mongodriver.ErrNoDocuments) {
		t.Error("IsRetryable(ErrNoDocuments) = true; the document will still be absent")
	}
}

func TestServerCodesRecorded(t *testing.T) {
	appErr := mongox.HandleError(writeErr(11000, "E11000 duplicate key error"), "users", nil)

	codes, ok := appErr.Fields["mongo_codes"].([]int)
	if !ok {
		t.Fatalf("mongo_codes = %v, want []int", appErr.Fields["mongo_codes"])
	}
	if len(codes) == 0 || codes[0] != 11000 {
		t.Errorf("mongo_codes = %v, want it to contain 11000", codes)
	}
}

func TestClientDisconnected(t *testing.T) {
	got := mongox.HandleError(mongodriver.ErrClientDisconnected, "users", nil).Type
	if got != errorx.ErrRepoConnection {
		t.Errorf("code = %q, want %q", got, errorx.ErrRepoConnection)
	}
}

func TestContextCancellationIsNotADatabaseFault(t *testing.T) {
	appErr := mongox.HandleError(context.Canceled, "users", nil)

	if appErr.Type != errorx.ErrRepoTimeout {
		t.Errorf("code = %q, want %q", appErr.Type, errorx.ErrRepoTimeout)
	}
	if got := appErr.Fields["error_type"]; got != "cancelled" {
		t.Errorf("error_type = %v, want \"cancelled\"", got)
	}
}

// An unmapped server code must still be a database error, not the generic
// fallback: we know it came from Mongo.
func TestUnmappedServerCodeIsDatabaseError(t *testing.T) {
	got := mongox.HandleError(cmdErr(9999, "SomethingNew", "a code we do not map"), "users", nil)

	if got.Type != errorx.ErrRepoDatabase {
		t.Errorf("code = %q, want %q", got.Type, errorx.ErrRepoDatabase)
	}
	if got.Details == "" {
		t.Error("Details is empty; the server's own message was dropped")
	}
}

func TestOriginalErrorRemainsComparable(t *testing.T) {
	appErr := mongox.HandleError(mongodriver.ErrNoDocuments, "users", nil)

	if !errors.Is(appErr, mongodriver.ErrNoDocuments) {
		t.Error("errors.Is lost the driver sentinel")
	}
}

// Repository codes are what the layer mappers understand; an EXT_* code here
// would not translate upward.
func TestClassifiesIntoRepositoryLayer(t *testing.T) {
	appErr := mongox.HandleError(writeErr(11000, "duplicate"), "users", nil)

	if got := errorx.GetLayer(appErr.Type); got != errorx.LayerRepository {
		t.Errorf("layer = %v, want %v", got, errorx.LayerRepository)
	}
}
