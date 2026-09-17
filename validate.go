package errorx

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// RegistryProblem is one thing wrong with the registry.
type RegistryProblem struct {
	// Code is the error code the problem concerns.
	Code string
	// Problem describes what is wrong, in one sentence.
	Problem string
}

func (p RegistryProblem) String() string {
	return fmt.Sprintf("%s: %s", p.Code, p.Problem)
}

// ValidateRegistry checks every registered code for the mistakes that are
// invisible at registration time and expensive later: two codes sharing one
// numeric code, a missing HTTP status, an untranslated message, a retry policy
// that contradicts itself.
//
// Call it from a test, or at startup after registering application codes. The
// registry is a table nobody reads once it passes a few dozen entries, and a
// duplicate numeric code is the kind of thing that surfaces as a client
// branching on the wrong error months later.
//
// It returns nil when everything checks out.
func ValidateRegistry() []RegistryProblem {
	var problems []RegistryProblem

	problems = append(problems, checkDuplicateNumerics()...)
	problems = append(problems, checkCodeMetadata()...)

	sort.Slice(problems, func(i, j int) bool {
		if problems[i].Code != problems[j].Code {
			return problems[i].Code < problems[j].Code
		}
		return problems[i].Problem < problems[j].Problem
	})
	return problems
}

// ValidateRegistryErr is ValidateRegistry as a single error, for callers that
// want to fail startup on a bad registry.
func ValidateRegistryErr() error {
	problems := ValidateRegistry()
	if len(problems) == 0 {
		return nil
	}

	lines := make([]string, 0, len(problems))
	for _, p := range problems {
		lines = append(lines, "  "+p.String())
	}
	return fmt.Errorf("errorx registry has %d problem(s):\n%s",
		len(problems), strings.Join(lines, "\n"))
}

// checkDuplicateNumerics finds numeric codes claimed by more than one code.
//
// Clients branch on the numeric code, so two codes sharing one makes those
// branches wrong in a way no amount of reading the string codes reveals.
func checkDuplicateNumerics() []RegistryProblem {
	// Every table, not just the registered codes: the collision most likely to
	// happen is an application registering a numeric that one of the built-in
	// repo/service/handler tables already owns, and scanning only the registry
	// would miss exactly that case.
	//
	// A code can legitimately appear in two tables — the newer REPO_* codes are
	// both hardcoded and registered — so ownership is deduplicated by code name
	// before anything is reported.
	seen := make(map[string]map[string]bool)
	for _, table := range []map[string]string{
		repoNumericCodes,
		serviceNumericCodes,
		handlerNumericCodes,
		legacyNumericCodes,
		registeredNumericCodes(),
	} {
		for code, numeric := range table {
			if numeric == "" {
				continue
			}
			if seen[numeric] == nil {
				seen[numeric] = make(map[string]bool)
			}
			seen[numeric][code] = true
		}
	}

	owners := make(map[string][]string, len(seen))
	for numeric, codes := range seen {
		for code := range codes {
			owners[numeric] = append(owners[numeric], code)
		}
	}

	var problems []RegistryProblem
	for numeric, codes := range owners {
		if len(codes) < 2 {
			continue
		}
		sort.Strings(codes)
		for _, code := range codes {
			others := make([]string, 0, len(codes)-1)
			for _, other := range codes {
				if other != code {
					others = append(others, other)
				}
			}
			problems = append(problems, RegistryProblem{
				Code: code,
				Problem: fmt.Sprintf("numeric code %s is also used by %s",
					numeric, strings.Join(others, ", ")),
			})
		}
	}
	return problems
}

// checkCodeMetadata validates each registered code on its own.
func checkCodeMetadata() []RegistryProblem {
	var problems []RegistryProblem

	for code := range registeredNumericCodes() {
		problems = append(problems, checkOneCode(code)...)
	}
	return problems
}

func checkOneCode(code string) []RegistryProblem {
	var problems []RegistryProblem

	add := func(problem string) {
		problems = append(problems, RegistryProblem{Code: code, Problem: problem})
	}

	numeric, _ := lookupNumericCode(code)
	if numeric == "" {
		add("has no numeric code")
	} else if _, err := strconv.Atoi(numeric); err != nil {
		// The numeric code is sent as a JSON number in the problem document. One
		// that is not an integer cannot be, and would be omitted from every
		// response for this code rather than silently change type.
		add(fmt.Sprintf("has numeric code %q, which is not an integer, so clients never receive it", numeric))
	}
	if GetHTTPStatus(code) == 0 {
		add("has no HTTP status, so the transport layer will guess")
	}

	mu.RLock()
	msg, hasMsg := userMessages[code]
	mu.RUnlock()

	switch {
	case !hasMsg:
		add("has no user message, so clients get the generic fallback")
	case msg.En == "":
		// English is the fallback every other language falls back to, so a
		// missing translation elsewhere degrades, but a missing English one
		// leaves nothing at all.
		add("has no English message, which is what every other language falls back to")
	default:
		if msg.Uz == "" {
			add("has no Uzbek translation")
		}
		if msg.Ru == "" {
			add("has no Russian translation")
		}
	}

	checkRetryPolicy(code, add)
	return problems
}

// checkRetryPolicy catches policies that contradict themselves. A retryable
// code with no attempt budget is never retried; a non-retryable one with a
// budget suggests somebody meant to enable it and did not.
func checkRetryPolicy(code string, add func(string)) {
	policy, ok := lookupRetryPolicy(code)
	if !ok {
		return
	}

	if policy.Retryable && policy.MaxRetries <= 0 {
		add("is marked retryable but allows 0 attempts, so it will never be retried")
	}
	if !policy.Retryable && policy.MaxRetries > 0 {
		add(fmt.Sprintf("is not retryable but declares %d attempts", policy.MaxRetries))
	}
	if policy.Retryable && GetRetryStrategy(code) == RetryNever {
		add("is marked retryable but its strategy is RetryNever")
	}
}
