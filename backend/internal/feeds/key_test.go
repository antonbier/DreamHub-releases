package feeds

import "testing"

func TestNewKeyIsUniqueAndValid(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		k, err := NewKey()
		if err != nil {
			t.Fatal(err)
		}
		if !ValidKey(k) {
			t.Fatalf("key %q is not valid by its own rule", k)
		}
		if seen[k] {
			t.Fatalf("key %q made twice", k)
		}
		seen[k] = true
	}
}

func TestValidKeyRefusesOtherShapes(t *testing.T) {
	for _, s := range []string{"", "short", "AAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAA/A", "AAAAAAAAAAAAAAAAAAAA.A", "AAAAAAAAAAAAAAAAAAAA%2F"} {
		if ValidKey(s) {
			t.Errorf("ValidKey(%q) = true", s)
		}
	}
	if !ValidKey("AAAAAAAAAAAAAAAAAAAAAA") {
		t.Error("22 base64url characters must be valid")
	}
}
