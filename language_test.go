package errorx

import (
	"context"
	"testing"
)

func TestNegotiateLanguage(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{"empty header means no preference", "", ""},
		{"exact match", "uz", "uz"},
		{"subtag falls back to its base language", "uz-UZ", "uz"},
		{"q-values decide, not order", "en-GB;q=0.8, ru;q=0.9", "ru"},
		{"equal quality keeps header order", "ru, uz", "ru"},
		{"unsupported languages are skipped", "de, fr, uz", "uz"},
		{"q=0 is a rejection", "uz;q=0, en", "en"},
		{"nothing supported means no preference", "de-DE, fr;q=0.9", ""},
		{"wildcard expresses no preference", "*", ""},
		{"whitespace and casing are tolerated", "  UZ-Latn-uz ;  q=0.7 ", "uz"},
		{"a malformed q-value falls back to 1.0", "uz;q=abc, ru;q=0.9", "uz"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := NegotiateLanguage(test.header); got != test.want {
				t.Fatalf("NegotiateLanguage(%q) = %q, want %q", test.header, got, test.want)
			}
		})
	}
}

func TestLanguageFromContext(t *testing.T) {
	t.Run("falls back to the process default", func(t *testing.T) {
		if got := LanguageFromContext(context.Background()); got != "en" {
			t.Fatalf("LanguageFromContext = %q, want the default %q", got, "en")
		}
	})

	t.Run("a nil context is not a panic", func(t *testing.T) {
		//nolint:staticcheck // passing nil is exactly what is under test
		if got := LanguageFromContext(nil); got != "en" {
			t.Fatalf("LanguageFromContext(nil) = %q, want %q", got, "en")
		}
	})

	t.Run("carries what WithLanguage set", func(t *testing.T) {
		ctx := WithLanguage(context.Background(), "ru")
		if got := LanguageFromContext(ctx); got != "ru" {
			t.Fatalf("LanguageFromContext = %q, want %q", got, "ru")
		}
	})

	t.Run("an unsupported language is ignored", func(t *testing.T) {
		ctx := WithLanguage(context.Background(), "de")
		if got := LanguageFromContext(ctx); got != "en" {
			t.Fatalf("LanguageFromContext = %q, want the default %q", got, "en")
		}
	})
}
