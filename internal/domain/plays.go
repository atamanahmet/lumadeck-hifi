package domain

import (
	"slices"
	"strings"
	"time"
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
