package search

import (
	"strings"
	"unicode"
)

type Config struct {
	ShortTokenWhitelist map[string]struct{}
	StopWords          map[string]struct{}
}

func DefaultConfig() Config {
	cfg := Config{
		ShortTokenWhitelist: map[string]struct{}{},
		StopWords:          map[string]struct{}{},
	}
	for _, token := range []string{"kyc", "aml", "pd", "ltv", "id", "ndfl", "2ndfl"} {
		cfg.ShortTokenWhitelist[token] = struct{}{}
	}
	for _, token := range []string{"и", "с", "для", "по", "от", "к", "a", "an", "the", "and", "or", "of", "to", "in", "on", "go", "do", "is", "as", "if"} {
		cfg.StopWords[token] = struct{}{}
	}
	return cfg
}

func (c *Config) AddShortTokens(tokens []string) []string {
	if c.ShortTokenWhitelist == nil {
		c.ShortTokenWhitelist = map[string]struct{}{}
	}
	if c.StopWords == nil {
		c.StopWords = DefaultConfig().StopWords
	}
	var warnings []string
	for _, raw := range tokens {
		token := normalize(raw)
		if token == "" || len(token) < 2 || len(token) > 10 {
			warnings = append(warnings, "invalid short token length: "+raw)
			continue
		}
		if !isASCIILetterDigit(token) {
			warnings = append(warnings, "invalid short token characters: "+raw)
			continue
		}
		if _, stop := c.StopWords[token]; stop {
			warnings = append(warnings, "short token is stop word: "+raw)
			continue
		}
		c.ShortTokenWhitelist[token] = struct{}{}
	}
	return warnings
}

func tokenizeWithConfig(text string, cfg Config) []string {
	text = normalize(text)
	var tokens []string
	var current []rune
	flush := func() {
		if len(current) == 0 {
			return
		}
		raw := string(current)
		current = nil
		token := stemRussian(raw)
		if _, stop := cfg.StopWords[token]; stop {
			return
		}
		if len([]rune(token)) >= 3 {
			tokens = append(tokens, token)
			return
		}
		if _, ok := cfg.ShortTokenWhitelist[token]; ok {
			tokens = append(tokens, token)
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current = append(current, r)
			continue
		}
		flush()
	}
	flush()
	return dedupe(tokens)
}

func splitIdentifierTokens(value string, cfg Config) []string {
	normalized := strings.NewReplacer("_", " ", "-", " ", "/", " ").Replace(value)
	return tokenizeWithConfig(splitCamelCase(normalized), cfg)
}

func splitCamelCase(s string) string {
	var out []rune
	var prev rune
	for i, r := range s {
		if i > 0 && unicode.IsLower(prev) && unicode.IsUpper(r) {
			out = append(out, ' ')
		}
		out = append(out, r)
		prev = r
	}
	return string(out)
}

func isASCIILetterDigit(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}
