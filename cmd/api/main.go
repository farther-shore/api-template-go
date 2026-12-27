// Command api is a starter backend for a Farther Shore business.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(context.Background(), os.Getenv, os.Stderr); err != nil {
		report(os.Stderr, err)
		os.Exit(1)
	}
}

// report writes why the service stopped, one line per problem, each under
// the service's name. Configuration problems arrive joined, one to a line.
func report(stderr io.Writer, err error) {
	for _, problem := range strings.Split(err.Error(), "\n") {
		// Nothing can be done about a standard error that is closed.
		_, _ = fmt.Fprintf(stderr, "api: %v\n", problem)
	}
}
