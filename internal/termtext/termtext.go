// Package termtext makes text from a repository safe to print on the
// user's terminal: a cloned repository's value must never drive it with a
// control sequence.
package termtext

import (
	"strconv"
	"unicode"
)

// Printable reports whether s has only printable characters (spaces
// included), so it can reach a terminal as it is.
func Printable(s string) bool {
	for _, r := range s {
		if !unicode.IsPrint(r) && r != ' ' {
			return false
		}
	}
	return true
}

// Text is s as it may be printed: quoted (its control characters escaped)
// when it holds any.
func Text(s string) string {
	if Printable(s) {
		return s
	}
	return strconv.Quote(s)
}
