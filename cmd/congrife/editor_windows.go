//go:build windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
)

// readLineTerm reads one command line from an interactive terminal f. On
// Windows the console player reads a plain, line-buffered line: the program
// stays fully usable, but arrow-key history navigation is not available in this
// build (the shared history lineEditor logic is still compiled, just unused).
func readLineTerm(f *os.File, out io.Writer, hist *history, prompt string) (string, error) {
	fmt.Fprint(out, prompt)
	b := bufio.NewScanner(f)
	if !b.Scan() {
		return "", io.EOF
	}
	return b.Text(), b.Err()
}
