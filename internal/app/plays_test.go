package app

import (
	"errors"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type counter struct{ counted []string }

func (c *counter) Length(string) time.Duration { return 100 * time.Second }
func (c *counter) Count(path string)           { c.counted = append(c.counted, path) }

func TestASongCountsOncePerStartWhenHalfWasHeard(t *testing.T) {
	r := newRig(domain.Disc{}, domain.ErrNoDisc)
	c := &counter{}
	r.svc.CountPlays(c)
	at := func(sec int) {
		r.svc.onAudio(AudioEvent{Kind: AudioPosition, Position: time.Duration(sec) * time.Second})
	}
	start := func() {
		r.svc.PlayFiles([]string{"a.flac"}, 0)
		r.svc.onAudio(AudioEvent{Kind: AudioStarted, Path: "a.flac"})
	}

	start()
	at(49)
	if len(c.counted) != 0 {
		t.Fatalf("counted %v before half", c.counted)
	}
	at(50)
	at(60)
	r.svc.onAudio(AudioEvent{Kind: AudioEnded, Path: "a.flac"})
	if len(c.counted) != 1 {
		t.Fatalf("counted %v, want one play", c.counted)
	}

	start()
	r.svc.onAudio(AudioEvent{Kind: AudioEnded, Path: "a.flac"})
	if len(c.counted) != 2 {
		t.Errorf("counted %v, want a play for a song that ended", c.counted)
	}
}

type memList struct {
	paths []string
	err   error
}

func (m *memList) Load() ([]string, error) { return m.paths, m.err }
func (m *memList) Save(p []string) error {
	m.paths = p
	return nil
}

func TestPlaylistAddsAllOrNoneAndRaisesItsRevisionOnChange(t *testing.T) {
	store := &memList{paths: []string{"a.flac"}}
	var published []int64
	p := NewPlaylist(store, 10, func(r int64) { published = append(published, r) }, nil)

	got, err := p.Add([]string{"a.flac", "d/b.flac", "d/b.flac"})
	if err != nil || len(got) != 2 {
		t.Fatalf("Add = %v, %v, want 2 paths", got, err)
	}
	if _, err := p.Add([]string{"a.flac"}); err != nil {
		t.Fatalf("Add of a listed path error = %v", err)
	}
	many := make([]string, maxPlaylist)
	for i := range many {
		many[i] = time.Duration(i).String()
	}
	if _, err := p.Add(many); !errors.Is(err, domain.ErrPlaylistFull) || len(store.paths) != 2 {
		t.Errorf("Add past the limit = %v with %d paths, want full and 2", err, len(store.paths))
	}
	p.Forget([]string{"d"})

	if len(store.paths) != 1 || store.paths[0] != "a.flac" {
		t.Errorf("paths = %v, want a.flac", store.paths)
	}
	if len(published) != 3 || published[2] != 12 {
		t.Errorf("published = %v, want 10, 11, 12", published)
	}
}

func TestPlaylistThatCannotBeReadIsNotWritten(t *testing.T) {
	store := &memList{paths: []string{"keep"}, err: errors.New("read failed")}
	p := NewPlaylist(store, 1, func(int64) {}, nil)

	if _, err := p.Add([]string{"a.flac"}); err == nil || store.paths[0] != "keep" || len(store.paths) != 1 {
		t.Errorf("Add = %v, stored %v, want an error and the old list", err, store.paths)
	}
}
