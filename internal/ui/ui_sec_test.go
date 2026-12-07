package ui

import (
	"strings"
	"testing"
)

func TestSanitizeStripsControlAndBidi(t *testing.T) {
	in := "\x1b[31mEvil\x1b]0;title\x07\u202Etxt\nline2"
	got := Sanitize(in)
	if strings.ContainsAny(got, "\x1b\x07\n\r") {
		t.Fatalf("control chars survived Sanitize: %q", got)
	}
	if strings.ContainsRune(got, '\u202E') {
		t.Fatalf("bidi override survived Sanitize: %q", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("abcdefghij", 5); got != "abcd…" {
		t.Fatalf("got %q, want %q", got, "abcd…")
	}
	if got := Truncate("abc", 5); got != "abc" {
		t.Fatalf("got %q, want %q", got, "abc")
	}
}
