package domain

import (
	"errors"
	"regexp"
)

// ErrNoNetwork means an online service could not be reached.
var ErrNoNetwork = errors.New("the online service cannot be reached")

// ErrServiceBusy means MusicBrainz refused every try.
var ErrServiceBusy = errors.New("MusicBrainz is busy, try again in a moment")

// ArtKind says what a picture is used for.
type ArtKind int

// The kinds of pictures.
const (
	ArtCover ArtKind = iota + 1
	ArtBooklet
)

// ArtRelease is one release of the archive with its pictures.
type ArtRelease struct {
	ID      string
	Title   string
	Format  string
	Country string
	Date    string
	Label   string
	Images  []string
}

// ArtImage is one picture of a release.
type ArtImage struct {
	ID      string
	Cover   bool
	Booklet bool
}

var (
	releaseID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)
	imageID   = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// ValidImage tells whether the two ids can name a picture of the archive.
func ValidImage(release, id string) bool {
	return releaseID.MatchString(release) && imageID.MatchString(id)
}
