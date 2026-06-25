package search

import (
	"strings"
	"unicode"
)

type Config struct {
	ShortTokenWhitelist map[string]struct{}
	StopWords          map[string]struct{}
}

type TokenPair struct {
	Normalized string
	Original   string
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

func tokenizePairsWithConfig(text string, cfg Config) []TokenPair {
	var pairs []TokenPair
	var current []rune
	flush := func() {
		if len(current) == 0 {
			return
		}
		original := string(current)
		current = nil
		token := stemRussian(normalize(original))
		if _, stop := cfg.StopWords[token]; stop {
			return
		}
		if len([]rune(token)) >= 3 {
			pairs = append(pairs, TokenPair{Normalized: token, Original: original})
			return
		}
		if _, ok := cfg.ShortTokenWhitelist[token]; ok {
			pairs = append(pairs, TokenPair{Normalized: token, Original: original})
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
	return dedupeTokenPairs(pairs)
}

func dedupeTokenPairs(pairs []TokenPair) []TokenPair {
	seen := map[string]struct{}{}
	out := make([]TokenPair, 0, len(pairs))
	for _, pair := range pairs {
		if _, ok := seen[pair.Normalized]; ok {
			continue
		}
		seen[pair.Normalized] = struct{}{}
		out = append(out, pair)
	}
	return out
}

func tokenizeWithConfig(text string, cfg Config) []string {
	pairs := tokenizePairsWithConfig(text, cfg)
	out := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		out = append(out, pair.Normalized)
	}
	return out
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
