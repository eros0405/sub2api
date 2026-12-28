//go:build unit

package service

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func nestedOpenAIJSON(open, close string, n int, inner string) string {
	return strings.Repeat(open, n) + inner + strings.Repeat(close, n)
}

var openAIEncryptedJSONEquivalenceCases = []string{
	``, ` `, `null`, `true`, `1`, `-0.5e+10`, `"x"`, `{}`, `[]`, ` {"a":1} `, "{\"a\":1}\n",
	`{"a":1}{}`, `1 2`, `{"a":1,}`, `[1,]`, `{"a"}`, `{1:2}`, `[`, `{"a":`, `"unterminated`,
	`{"a":1,"a":2}`, `{"a":1,"\u0061":2}`, `{"é":1,"\u00e9":2}`, `{"a":{"b":1},"b":{"b":1}}`,
	`[{"a":1},{"a":1}]`, `{"a":[{"x":1,"x":2}]}`, `{"":1,"":2}`, `{"\"":1}`, `{"\\":1,"\\\\":2}`,
	`"\ud800"`, `"\udc00"`, `"\ud83d\ude00"`, `{"\ud800":1,"\ud801":2}`, `{"\ud800":1,"\ufffd":2}`,
	"\"\xff\"", "{\"\xff\":1,\"\xfe\":2}", "{\"\xff\":1,\"\ufffd\":2}", "\ufeff{}", "\"a\x00b\"", "\"\t\"",
	`{"s":"[[[[{{{{"}`, `{"s":"\"]]]}}}"}`, `012`, `1.`, `.5`, `+1`, `NaN`, `1e400`,
	nestedOpenAIJSON("[", "]", 127, "1"), nestedOpenAIJSON("[", "]", 128, "1"),
	nestedOpenAIJSON("[", "]", 128, ""), nestedOpenAIJSON("[", "]", 129, ""),
	nestedOpenAIJSON("[", "]", 129, "1"), nestedOpenAIJSON(`{"a":`, "}", 128, "1"),
	nestedOpenAIJSON(`{"a":`, "}", 129, "{}"), nestedOpenAIJSON("[", "]", 20000, ""),
}

func requireOpenAIEncryptedJSONEquivalent(t *testing.T, payload []byte) {
	t.Helper()
	want := openAIEncryptedJSONUnambiguousLegacy(payload)
	got := openAIEncryptedJSONUnambiguous(payload)
	require.Equalf(t, want, got, "payload %q", truncateForMessage(payload))
	if openAIEncryptedJSONUnambiguousFast(payload) {
		require.Truef(t, want, "fast path accepted a payload the legacy check rejects: %q", truncateForMessage(payload))
	}
}

func truncateForMessage(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "..."
	}
	return string(b)
}

func TestOpenAIEncryptedJSONUnambiguousMatchesLegacy(t *testing.T) {
	for _, c := range openAIEncryptedJSONEquivalenceCases {
		requireOpenAIEncryptedJSONEquivalent(t, []byte(c))
	}
}

func TestOpenAIEncryptedJSONUnambiguousMatchesLegacyRandomized(t *testing.T) {
	rng := rand.New(rand.NewSource(20261228))
	for i := 0; i < 20000; i++ {
		requireOpenAIEncryptedJSONEquivalent(t, randomOpenAIJSON(rng))
	}
}

func FuzzOpenAIEncryptedJSONUnambiguousMatchesLegacy(f *testing.F) {
	for _, c := range openAIEncryptedJSONEquivalenceCases {
		f.Add([]byte(c))
	}
	f.Fuzz(func(t *testing.T, payload []byte) {
		requireOpenAIEncryptedJSONEquivalent(t, payload)
	})
}

// randomOpenAIJSON builds mostly-valid JSON with small key alphabets so that
// duplicate and escaped-duplicate names are common, then sometimes corrupts it.
func randomOpenAIJSON(rng *rand.Rand) []byte {
	var b strings.Builder
	writeRandomOpenAIJSONValue(rng, &b, 0)
	out := []byte(b.String())
	if len(out) > 0 && rng.Intn(4) == 0 {
		corrupt := []byte{'"', '\\', '{', '}', '[', ']', ',', ':', 0xff, 'u'}
		out[rng.Intn(len(out))] = corrupt[rng.Intn(len(corrupt))]
	}
	return out
}

func writeRandomOpenAIJSONValue(rng *rand.Rand, b *strings.Builder, depth int) {
	kind := rng.Intn(7)
	if depth > 6 {
		kind = rng.Intn(4)
	}
	switch kind {
	case 0:
		b.WriteString([]string{"null", "true", "false"}[rng.Intn(3)])
	case 1:
		fmt.Fprintf(b, "%d", rng.Intn(2000)-1000)
	case 2, 3:
		b.WriteString(randomOpenAIJSONString(rng))
	case 4, 5:
		b.WriteByte('{')
		for i, n := 0, rng.Intn(4); i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(randomOpenAIJSONString(rng))
			b.WriteByte(':')
			writeRandomOpenAIJSONValue(rng, b, depth+1)
		}
		b.WriteByte('}')
	default:
		b.WriteByte('[')
		for i, n := 0, rng.Intn(4); i < n; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			writeRandomOpenAIJSONValue(rng, b, depth+1)
		}
		b.WriteByte(']')
	}
}

func randomOpenAIJSONString(rng *rand.Rand) string {
	parts := []string{"a", "b", `\u0061`, `\"`, `\\`, "é", `\u00e9`, `\ud800`, `\ud83d\ude00`, "\xff", `\n`, "[", "}"}
	var b strings.Builder
	b.WriteByte('"')
	for i, n := 0, rng.Intn(3); i < n; i++ {
		b.WriteString(parts[rng.Intn(len(parts))])
	}
	b.WriteByte('"')
	return b.String()
}

// syntheticOpenAIResponsesBody approximates a large Responses request: many
// input items with long text and an opaque encrypted_content blob.
func syntheticOpenAIResponsesBody(items int) []byte {
	var b strings.Builder
	b.WriteString(`{"model":"gpt-test","stream":true,"input":[`)
	text := strings.Repeat(`lorem ipsum \"quoted\" dolor sit amet, `, 40)
	blob := strings.Repeat("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVo", 30)
	for i := 0; i < items; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"type":"message","role":"user","content":[{"type":"input_text","text":"%d %s"}]},`, i, text)
		fmt.Fprintf(&b, `{"type":"reasoning","id":"rs_%d","summary":[],"encrypted_content":"%s"}`, i, blob)
	}
	b.WriteString(`],"tools":[{"type":"function","name":"shell","parameters":{"type":"object","properties":{"cmd":{"type":"string"}}}}]}`)
	return []byte(b.String())
}

func TestOpenAIEncryptedJSONUnambiguousSyntheticBodies(t *testing.T) {
	for _, n := range []int{0, 1, 50, 400} {
		body := syntheticOpenAIResponsesBody(n)
		require.True(t, openAIEncryptedJSONUnambiguousFast(body))
		requireOpenAIEncryptedJSONEquivalent(t, body)
	}
}

func BenchmarkOpenAIEncryptedJSONUnambiguous(b *testing.B) {
	for _, n := range []int{50, 400} {
		body := syntheticOpenAIResponsesBody(n)
		b.Run(fmt.Sprintf("legacy/%dKB", len(body)>>10), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				openAIEncryptedJSONUnambiguousLegacy(body)
			}
		})
		b.Run(fmt.Sprintf("current/%dKB", len(body)>>10), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				openAIEncryptedJSONUnambiguous(body)
			}
		})
	}
}
