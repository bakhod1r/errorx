package errorx_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
)

// The registry is a table nobody re-reads once it passes a few dozen entries.
// A duplicate numeric code or a missing translation surfaces months later as a
// client branching on the wrong error, so it is checked mechanically.
func TestRegistryIsValid(t *testing.T) {
	problems := errorx.ValidateRegistry()
	for _, p := range problems {
		t.Errorf("registry problem: %s", p)
	}
}

func TestValidateRegistryErrIsNilWhenClean(t *testing.T) {
	if err := errorx.ValidateRegistryErr(); err != nil {
		t.Errorf("ValidateRegistryErr() = %v, want nil", err)
	}
}

// A code registered with a numeric already in use must be reported: clients
// branch on the numeric code, so a collision silently misroutes them.
func TestValidateRegistryFindsDuplicateNumeric(t *testing.T) {
	const code = "TEST_DUPLICATE_NUMERIC"
	t.Cleanup(func() { errorx.UnregisterDomainCode(code) })

	errorx.RegisterDomainCode(errorx.DomainCode{
		Code:        code,
		Numeric:     errorx.CodeRepoNotFound, // already owned by REPO_NOT_FOUND
		HTTPStatus:  404,
		Severity:    errorx.SeverityLow,
		Category:    errorx.CategoryData,
		ServiceCode: errorx.ErrServiceNotFound,
		Message:     errorx.UserMessage{En: "en", Uz: "uz", Ru: "ru"},
	})

	if !hasProblemFor(errorx.ValidateRegistry(), code, "numeric code") {
		t.Error("a duplicated numeric code was not reported")
	}
}

// A retryable policy with no attempt budget never retries, which reads as
// "retries are enabled" everywhere except at the moment it matters.
func TestValidateRegistryFindsContradictoryRetryPolicy(t *testing.T) {
	const code = "TEST_CONTRADICTORY_RETRY"
	t.Cleanup(func() { errorx.UnregisterDomainCode(code) })

	errorx.RegisterDomainCode(errorx.DomainCode{
		Code:        code,
		Numeric:     "999901",
		HTTPStatus:  503,
		Severity:    errorx.SeverityHigh,
		Category:    errorx.CategorySystem,
		Retry:       errorx.RetryPolicy{Retryable: true, MaxRetries: 0},
		ServiceCode: errorx.ErrServiceDependency,
		Message:     errorx.UserMessage{En: "en", Uz: "uz", Ru: "ru"},
	})

	if !hasProblemFor(errorx.ValidateRegistry(), code, "0 attempts") {
		t.Error("a retryable policy with no attempts was not reported")
	}
}

func TestValidateRegistryFindsMissingTranslation(t *testing.T) {
	const code = "TEST_MISSING_TRANSLATION"
	t.Cleanup(func() { errorx.UnregisterDomainCode(code) })

	errorx.RegisterDomainCode(errorx.DomainCode{
		Code:        code,
		Numeric:     "999902",
		HTTPStatus:  400,
		Severity:    errorx.SeverityLow,
		Category:    errorx.CategoryValidation,
		ServiceCode: errorx.ErrServiceValidation,
		Message:     errorx.UserMessage{En: "only english"},
	})

	problems := errorx.ValidateRegistry()
	if !hasProblemFor(problems, code, "Uzbek") || !hasProblemFor(problems, code, "Russian") {
		t.Error("missing translations were not reported")
	}
}

func hasProblemFor(problems []errorx.RegistryProblem, code, substr string) bool {
	for _, p := range problems {
		if p.Code == code && strings.Contains(p.Problem, substr) {
			return true
		}
	}
	return false
}

// The root package must never pull in a driver. Importing errorx for its error
// type should not drag pgx, MinIO, Kafka, and a Mongo client into a binary that
// uses none of them — that promise is the reason the adapters are separate
// packages at all, and only a mechanical check keeps it true.
func TestRootPackageStaysDriverFree(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skipf("go list unavailable: %v", err)
	}

	forbidden := []string{
		"github.com/jackc/pgx",
		"github.com/minio/minio-go",
		"github.com/redis/go-redis",
		"github.com/segmentio/kafka-go",
		"github.com/rabbitmq/amqp091-go",
		"github.com/nats-io/nats.go",
		"go.mongodb.org/mongo-driver",
		"github.com/go-sql-driver/mysql",
		"github.com/ClickHouse/clickhouse-go",
	}

	for _, dep := range strings.Split(string(out), "\n") {
		for _, bad := range forbidden {
			if strings.HasPrefix(dep, bad) {
				t.Errorf("root package depends on %s; drivers belong to their adapter only", dep)
			}
		}
	}
}
