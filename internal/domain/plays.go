package domain

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// playedAfter counts a long song as played.
const playedAfter = 4 * time.Minute

// CountsAsPlay tells whether enough of a song was heard. A zero length means
// the length is not known.
func CountsAsPlay(heard, length time.Duration) bool {
	return heard >= playedAfter || length > 0 && heard >= length/2
}

// Covers tells whether path is one of the removed songs or inside a removed folder.
func Covers(removed []string, path string) bool {
	return slices.ContainsFunc(removed, func(r string) bool { return path == r || strings.HasPrefix(path, r+"/") })
}

// Renamed returns path as it reads after the folder from became to.
func Renamed(path, from, to string) string {
	if rest, ok := strings.CutPrefix(path, from+"/"); ok {
		return to + "/" + rest
	}
	if path == from {
		return to
	}
	return path
}

// ValidName tells whether name can be the name of a folder, with no folder part.
func ValidName(name string) bool {
	return name != "" && len(name) <= 255 && utf8.ValidString(name) && !strings.HasPrefix(name, ".") &&
		!strings.ContainsFunc(name, func(r rune) bool { return r == '/' || r == '\\' || !unicode.IsPrint(r) })
}
