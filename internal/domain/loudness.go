package domain

import "errors"

// ErrInvalidRange means the volume range is outside its limits.
var ErrInvalidRange = errors.New("min_db and max_db must be -750 to 0, with min_db below max_db")

// VolumeRange is how loud the lowest and the highest volume level are, in dB
// below full output.
type VolumeRange struct {
	MinDB int
	MaxDB int
}

// DefaultVolumeRange is used until the user sets another one.
var DefaultVolumeRange = VolumeRange{MinDB: -60, MaxDB: 0}

// Validate checks the limits.
func (r VolumeRange) Validate() error {
	if r.MinDB < -750 || r.MaxDB > 0 || r.MinDB >= r.MaxDB {
		return ErrInvalidRange
	}
	return nil
}
