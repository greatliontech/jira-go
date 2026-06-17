// Package names provides the string-to-identifier conversions the
// generator uses when turning spec names (camelCase, snake_case,
// kebab-case, spaces) into Go-friendly identifiers. Every function is
// pure; no package state beyond the initialism set.
package names

import (
	"strings"
	"unicode"
)

// initialisms the generator capitalises wholesale. Extend in
// initialisms.go.
var initialisms = defaultInitialisms()

// Register adds an acronym to the initialism set (all-caps form).
func Register(acronym string) {
	initialisms[strings.ToUpper(acronym)] = true
}

// TypeName turns a spec schema or tag name into an exported Go type name.
// Handles camelCase, snake_case, kebab-case, and spaces.
func TypeName(s string) string {
	parts := splitWords(s)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(titleWithInitialism(p))
	}
	return b.String()
}

// FieldName turns a JSON field name into an exported Go field name.
func FieldName(s string) string { return TypeName(s) }

// ParamName turns a spec parameter name (camelCase or snake_case) into an
// unexported Go parameter name: first word lowercased, the rest with
// initialism handling.
func ParamName(s string) string {
	parts := splitWords(s)
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.ToLower(parts[0]))
	for _, p := range parts[1:] {
		b.WriteString(titleWithInitialism(p))
	}
	return b.String()
}

// CanonicalParamKey normalises a name for case- and separator-insensitive
// lookup: lowercased, underscores and hyphens stripped. "issue_id_or_key",
// "issueIdOrKey", and "issue-id-or-key" all collapse to "issueidorkey".
func CanonicalParamKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '_' || r == '-' {
			continue
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// LowerASCII lowercases ASCII letters without touching non-ASCII runes.
// Used for generated-file naming (gen_<lower>.go).
func LowerASCII(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out = append(out, c)
	}
	return string(out)
}

// SplitWords breaks a string into word tokens on non-letter/digit
// boundaries and on camelCase humps.
func SplitWords(s string) []string { return splitWords(s) }

func splitWords(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, splitCamel(p)...)
	}
	return out
}

func splitCamel(s string) []string {
	if s == "" {
		return nil
	}
	out := []string{}
	start := 0
	rs := []rune(s)
	for i := 1; i < len(rs); i++ {
		if unicode.IsUpper(rs[i]) && unicode.IsLower(rs[i-1]) {
			out = append(out, string(rs[start:i]))
			start = i
		}
	}
	out = append(out, string(rs[start:]))
	return out
}

func titleWithInitialism(p string) string {
	if p == "" {
		return ""
	}
	up := strings.ToUpper(p)
	if initialisms[up] {
		return up
	}
	return strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
}
