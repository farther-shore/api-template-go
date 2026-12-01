// Package example is the service's business logic. It knows nothing about
// HTTP or Farther Shore, which keeps it easy to test and to reuse.
//
// Replace it with your own domain packages.
package example

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxMessageLength is the longest message Greet accepts, in characters.
const MaxMessageLength = 280

// ErrMessageTooLong is returned for a message over [MaxMessageLength].
var ErrMessageTooLong = errors.New("message is too long")

// Greeting is the result of [Greet].
type Greeting struct {
	Message string
	// Units is how much the request used of the example_units meter.
	Units int64
}

// Greet returns the greeting for a message, defaulting to "Hello".
func Greet(message string) (Greeting, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "Hello"
	}
	if utf8.RuneCountInString(message) > MaxMessageLength {
		return Greeting{}, ErrMessageTooLong
	}
	return Greeting{Message: message, Units: 1}, nil
}
