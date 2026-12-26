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
