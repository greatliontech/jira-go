// Package validate carries the value-validation helpers the generated
// Jira client calls before issuing an HTTP request, so malformed input
// fails locally with a clear message instead of producing an ambiguous
// server 400. The helpers live here so a fix lives in exactly one place.
//
// Only the checks that cannot be expressed as a trivial inline expression
// live here. The generated validators emit required-non-empty and
// array-length checks inline (`req.Field == ""`, `len(req.Field) < n`) and
// call these helpers only for UUID format, regex patterns, json.Number
// bound coercion, and untagged-union key probing.
package validate

import (
	"encoding/json"
	"regexp"
	"sync"
)

// IsUUID reports whether s is in the RFC 4122 canonical form: 8-4-4-4-12
// hex digits separated by dashes, no braces, no URN wrapper. Used by
// generated path-param validators for params the spec declares as
// format: uuid.
func IsUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			switch {
			case r >= '0' && r <= '9':
			case r >= 'a' && r <= 'f':
			case r >= 'A' && r <= 'F':
			default:
				return false
			}
		}
	}
	return true
}

// patternCache memoises compiled regexes across the process lifetime.
// Spec patterns are bounded and known at build time, so growth is bounded.
var patternCache sync.Map

// MatchPattern reports whether s matches the regex pattern. The pattern is
// compiled once per unique value and cached; a malformed spec pattern
// panics on first use rather than silently letting input through. Pattern
// comes from the OpenAPI spec, never from user input.
func MatchPattern(pattern, s string) bool {
	v, ok := patternCache.Load(pattern)
	if !ok {
		re := regexp.MustCompile(pattern)
		v, _ = patternCache.LoadOrStore(pattern, re)
	}
	return v.(*regexp.Regexp).MatchString(s)
}

// NumberAsFloat coerces a json.Number into a float64 for spec-declared
// minimum/maximum bound checks. Non-numeric or empty values return 0 so
// the guard only fires on true out-of-range values; malformed numbers
// fail server-side.
func NumberAsFloat(n json.Number) float64 {
	if n == "" {
		return 0
	}
	f, err := n.Float64()
	if err != nil {
		return 0
	}
	return f
}

// HasJSONKey reports whether the decoded probe map contains key. Used by
// untagged-union decoders that probe a variant's required fields.
func HasJSONKey(probe map[string]json.RawMessage, key string) bool {
	_, ok := probe[key]
	return ok
}
