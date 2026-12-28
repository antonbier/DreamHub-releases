package httpx

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestCapReader_PassesWhatFitsAndRefusesMore(t *testing.T) {
	b, err := io.ReadAll(CapReader(strings.NewReader("12345"), 5))
	if err != nil || string(b) != "12345" {
		t.Fatalf("exactly the limit: %q %v", b, err)
	}
	if _, err := io.ReadAll(CapReader(strings.NewReader("123456"), 5)); !errors.Is(err, ErrAnswerTooLarge) {
		t.Fatalf("one byte over: %v", err)
	}
}
