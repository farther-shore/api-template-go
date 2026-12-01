package example

import (
	"errors"
	"strings"
	"testing"
)

func TestGreet(t *testing.T) {
	for input, want := range map[string]string{
		"":        "Hello",
		"   ":     "Hello",
		"Hi":      "Hi",
		"  Hi  ":  "Hi",
		"héllo ☕": "héllo ☕",
	} {
		got, err := Greet(input)
		if err != nil || got.Message != want || got.Units != 1 {
			t.Errorf("Greet(%q) = %+v, %v; want %q", input, got, err, want)
		}
	}
}

func TestGreetLimitsLengthInCharacters(t *testing.T) {
	if _, err := Greet(strings.Repeat("é", MaxMessageLength)); err != nil {
		t.Errorf("a message at the limit was refused: %v", err)
	}
	if _, err := Greet(strings.Repeat("é", MaxMessageLength+1)); !errors.Is(err, ErrMessageTooLong) {
		t.Errorf("a message over the limit: %v", err)
	}
}
