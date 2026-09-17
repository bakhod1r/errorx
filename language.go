package errorx

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// SupportedLanguages are the languages a registered message can be written in,
// in the order they are preferred when a client expresses no preference of its
// own. It mirrors the fields of UserMessage.
var SupportedLanguages = []string{"en", "uz", "ru"}

// ContextKeyLanguage carries the language a response should be rendered in.
const ContextKeyLanguage ContextKey = "language"

// WithLanguage returns a context that renders problem titles in lang.
//
// It is what makes localization per-request rather than per-process:
// SetProblemLanguage picks the default for a service, this picks the language
// for one caller. Middleware normally sets it from Accept-Language or from the
// authenticated user's profile:
//
//	ctx := errorx.WithLanguage(r.Context(), errorx.NegotiateLanguage(r.Header.Get("Accept-Language")))
//
// An unsupported or empty lang is ignored, so a bad header degrades to the
// service default instead of to an untranslated response.
func WithLanguage(ctx context.Context, lang string) context.Context {
	lang = normalizeLanguage(lang)
	if lang == "" {
		return ctx
	}
	return context.WithValue(ctx, ContextKeyLanguage, lang)
}

// LanguageFromContext returns the language the context carries, falling back to
// the language set by SetProblemLanguage.
func LanguageFromContext(ctx context.Context) string {
	if ctx != nil {
		if lang, ok := ctx.Value(ContextKeyLanguage).(string); ok && lang != "" {
			return lang
		}
	}
	return currentProblemLang()
}

// NegotiateLanguage picks the best supported language for an Accept-Language
// header, honoring q-values and matching a subtag to its base language, so
// "uz-UZ" selects "uz" and "en-GB;q=0.8, ru;q=0.9" selects "ru".
//
// It returns "" when the header is empty or names nothing supported, which the
// caller should read as "use the default" rather than as an error: a client
// asking for a language a service has no messages in is not a failed request.
func NegotiateLanguage(header string) string {
	if strings.TrimSpace(header) == "" {
		return ""
	}

	type candidate struct {
		lang    string
		quality float64
		order   int
	}

	var candidates []candidate
	for i, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		tag, quality := part, 1.0
		if before, params, found := strings.Cut(part, ";"); found {
			tag = before
			for _, param := range strings.Split(params, ";") {
				key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
				if !ok || strings.TrimSpace(key) != "q" {
					continue
				}
				parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				if err != nil {
					continue
				}
				quality = parsed
			}
		}

		// q=0 means "not acceptable", which is a rejection, not a weak preference.
		if quality <= 0 {
			continue
		}
		lang := normalizeLanguage(tag)
		if lang == "" {
			continue
		}
		candidates = append(candidates, candidate{lang: lang, quality: quality, order: i})
	}

	if len(candidates) == 0 {
		return ""
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].quality != candidates[j].quality {
			return candidates[i].quality > candidates[j].quality
		}
		return candidates[i].order < candidates[j].order
	})
	return candidates[0].lang
}

// normalizeLanguage reduces a tag to a supported language, or "".
func normalizeLanguage(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" || tag == "*" {
		return ""
	}
	if base, _, found := strings.Cut(tag, "-"); found {
		tag = base
	}
	for _, supported := range SupportedLanguages {
		if tag == supported {
			return tag
		}
	}
	return ""
}
