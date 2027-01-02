package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type fakeRange struct {
	saved, applied domain.VolumeRange
	fail           error
}

func (f *fakeRange) Load() domain.VolumeRange        { return domain.DefaultVolumeRange }
func (f *fakeRange) Save(r domain.VolumeRange) error { f.saved = r; return nil }
func (f *fakeRange) SetRange(_ context.Context, r domain.VolumeRange) error {
	f.applied = r
	return f.fail
}

func TestVolumeRangeIsAppliedSavedAndChecked(t *testing.T) {
	f := &fakeRange{}
	l := NewLoudness(f, f, slog.New(slog.DiscardHandler))
	want := domain.VolumeRange{MinDB: -65, MaxDB: -6}

	if err := l.SetRange(context.Background(), want); err != nil {
		t.Fatalf("SetRange(%v) = %v, want nil", want, err)
	}
	bad := domain.VolumeRange{MinDB: -751, MaxDB: 0}
	if err := l.SetRange(context.Background(), bad); !errors.Is(err, domain.ErrInvalidRange) {
		t.Errorf("SetRange(%v) = %v, want invalid range", bad, err)
	}
	f.fail = errors.New("no mpv")
	if err := l.SetRange(context.Background(), domain.DefaultVolumeRange); !errors.Is(err, domain.ErrPlayerUnavailable) {
		t.Errorf("SetRange with no mpv = %v, want player unavailable", err)
	}

	if l.Range() != want || f.saved != want {
		t.Errorf("range = %v, saved = %v, want %v", l.Range(), f.saved, want)
	}
}
