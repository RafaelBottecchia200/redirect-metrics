package redirect

import (
	"regexp"
	"testing"
)

func TestTargetValidation(t *testing.T) {
	for _, target := range []string{"javascript:alert(1)", "//example.org", "http://", "https://name:secret@example.org", "https://example.org\\path"} {
		if _, err := ValidateTarget(target); err == nil {
			t.Errorf("accepted %q", target)
		}
	}
	if url, err := ValidateTarget("https://example.org/menu?q=breakfast"); err != nil || url != "https://example.org/menu?q=breakfast" {
		t.Fatalf("invalid normalization: %q, %v", url, err)
	}
}

func TestGeneratedCodeFormat(t *testing.T) {
	allowed := regexp.MustCompile(`^[A-Za-z0-9_-]{10}$`)
	for i := 0; i < 100; i++ {
		code, err := Code()
		if err != nil || !allowed.MatchString(code) {
			t.Fatalf("unexpected code %q: %v", code, err)
		}
	}
}
