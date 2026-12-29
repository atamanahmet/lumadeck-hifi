package domain

import "time"

// Song is one music file. Path is relative to the music folder, with slashes.
// Empty strings, a zero Year, Number or Length mean the file does not say.
type Song struct {
	Path   string
	Title  string
	Artist string
	Album  string
	Genres []string
	Year   int
	Number int
	Length time.Duration
	Added  time.Time
}
