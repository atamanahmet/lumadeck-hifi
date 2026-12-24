package domain

// MetaStatus tells how far the metadata lookup of a disc is.
type MetaStatus int

const (
	MetaPending MetaStatus = iota + 1
	MetaFound
	MetaNone
	MetaFailed
)

func (m MetaStatus) String() string {
	switch m {
	case MetaPending:
		return "pending"
	case MetaFound:
		return "found"
	case MetaNone:
		return "none"
	case MetaFailed:
		return "failed"
	}
	return "unknown"
}

// ReleaseTrack is the name of one track of a release.
type ReleaseTrack struct {
	Title  string
	Artist string
}

// Release is an album that matches a disc. Year is 0 when unknown.
// Tracks is empty when the release tracks do not fit the disc.
type Release struct {
	ID     string
	Title  string
	Artist string
	Year   int
	Tracks []ReleaseTrack
}

// Metadata is what is known about the names and the cover of a disc.
// Selected is an index into Releases and is only valid when Status is MetaFound.
type Metadata struct {
	Status   MetaStatus
	Releases []Release
	Selected int
	HasCover bool
}
