//go:build !linux

package musicfolder

import "time"

// birthTime returns fallback, only Linux is asked for the creation time.
func birthTime(_ string, fallback time.Time) time.Time {
	return fallback
}
