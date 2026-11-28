package server

// DESIGN CHECKPOINT ONLY (#859): the switch between the options for untitled
// posts. Removed, with its template branches, once the owner picks one.

import (
	"os"
	"strings"
	"unicode"
)

// untitledOption is the option RSS_DESIGN_UNTITLED picks: 1 (a post row,
// the default), 2 (the first sentence as the headline) or 3 (the headline
// without the repeated excerpt).
func untitledOption() int {
	switch os.Getenv("RSS_DESIGN_UNTITLED") {
	case "2":
		return 2
	case "3":
		return 3
	}
	return 1
}

// firstSentence splits s after its first sentence, for option 2.
func firstSentence(s string) [2]string {
	rs := []rune(s)
	for i, r := range rs {
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(rs) || unicode.IsSpace(rs[i+1])) {
			return [2]string{string(rs[:i+1]), strings.TrimSpace(string(rs[i+1:]))}
		}
	}
	return [2]string{s, ""}
}
