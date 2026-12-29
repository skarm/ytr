package httpheader_test

import (
	"strings"
	"testing"

	"github.com/skarm/ytr/internal/httpheader"
)

func TestRequestHeaderPolicy(t *testing.T) {
	for _, name := range []string{"", "a:b", "a b", "a\n", "Я", "HOST", "X-Org-Id", "x-cloud-org-id", "Authorization", "Content-Type", "Content-Length", "Transfer-Encoding"} {
		const secret = "private"
		if err := httpheader.Validate(name, secret); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if err := httpheader.Validate("If-Match", `"7"`); err != nil {
		t.Fatal(err)
	}
	for i := range 128 {
		value := string(byte(i))
		valid := i >= 32 && i != 127
		if (httpheader.Validate("X-Test", value) == nil) != valid || httpheader.ValidFilename(value) != (valid || i == 9) {
			t.Errorf("unexpected policy for byte %d", i)
		}
	}
}

func TestTokenAlphabet(t *testing.T) {
	// RFC 9110 §5.6.2 defines a token as one or more visible ASCII
	// characters excluding these delimiters.
	const delimiters = `"(),/:;<=>?@[\]{}`
	if httpheader.ValidToken("") {
		t.Fatal("empty token accepted")
	}
	for i := range 256 {
		name := "x" + string([]byte{byte(i)}) + "z"
		want := i >= '!' && i <= '~' && !strings.ContainsRune(delimiters, rune(i))
		if httpheader.ValidToken(name) != want {
			t.Errorf("name %q: want valid=%t", name, want)
		}
	}
}
