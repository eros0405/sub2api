//go:build goexperiment.jsonv2

package service

import (
	"bytes"
	"encoding/json/jsontext"
)

// openAIEncryptedJSONMaxFastDepth is conservative: the legacy check rejects
// values nested inside more than 128 containers, and anything at or beyond
// this nesting is left to the legacy decoder to decide exactly.
const openAIEncryptedJSONMaxFastDepth = 128

// openAIEncryptedJSONUnambiguousFast reports true only when the payload is a
// single RFC 7493 JSON value (valid UTF-8, valid escapes, no duplicate object
// names after unescaping) whose nesting stays below the legacy depth bound.
// A false result means "not proven here", not "ambiguous".
func openAIEncryptedJSONUnambiguousFast(payload []byte) bool {
	if !openAIJSONNestingBelow(payload, openAIEncryptedJSONMaxFastDepth) {
		return false
	}
	// With no options, IsValid rejects invalid UTF-8, invalid escapes and
	// duplicate names, and requires exactly one top-level value.
	return jsontext.Value(payload).IsValid()
}

// openAIJSONNestingBelow reports whether container nesting never reaches
// limit. It ignores brackets inside strings and does not validate syntax.
func openAIJSONNestingBelow(payload []byte, limit int) bool {
	depth := 0
	for i := 0; i < len(payload); i++ {
		switch payload[i] {
		case '"':
			end, ok := openAIJSONStringEnd(payload, i+1)
			if !ok {
				// Unterminated string: invalid JSON, let the caller reject it.
				return true
			}
			i = end
		case '{', '[':
			depth++
			if depth >= limit {
				return false
			}
		case '}', ']':
			depth--
		}
	}
	return true
}

// openAIJSONStringEnd returns the index of the closing quote of a string whose
// content starts at from.
func openAIJSONStringEnd(payload []byte, from int) (int, bool) {
	for from < len(payload) {
		rel := bytes.IndexByte(payload[from:], '"')
		if rel < 0 {
			return 0, false
		}
		quote := from + rel
		backslashes := 0
		for j := quote - 1; j >= from && payload[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 0 {
			return quote, true
		}
		from = quote + 1
	}
	return 0, false
}
