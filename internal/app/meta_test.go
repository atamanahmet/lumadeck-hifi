package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type fakeSource struct {
	mu       sync.Mutex
	releases []domain.Release
	err      error
	covers   map[string][]byte
	lookups  int
	fetched  []string
}

func (f *fakeSource) Lookup(context.Context, domain.Disc) ([]domain.Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups++
	return f.releases, f.err
}

func (f *fakeSource) Cover(_ context.Context, release string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetched = append(f.fetched, release)
	if c, ok := f.covers[release]; ok {
		return c, nil
	}
	return nil, domain.ErrNoCover
}

type fakeCache struct {
	mu       sync.Mutex
	releases map[string][]domain.Release
	selected map[string]string
	covers   map[string][]byte
}

func newFakeCache() *fakeCache {
	return &fakeCache{
		releases: map[string][]domain.Release{},
		selected: map[string]string{},
		covers:   map[string][]byte{},
	}
}

func (f *fakeCache) Load(id string) ([]domain.Release, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.releases[id]
	return r, f.selected[id], ok
}

func (f *fakeCache) Save(id string, r []domain.Release, sel string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases[id], f.selected[id] = r, sel
	return nil
}

func (f *fakeCache) LoadCover(release string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.covers[release]
	return c, ok
}

func (f *fakeCache) SaveCover(release string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.covers[release] = data
	return nil
}

func (f *fakeCache) chosen(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.selected[id]
}

func twoReleases() []domain.Release {
	return []domain.Release{
		{ID: "r1", Title: "First", Artist: "A", Year: 1999, Tracks: []domain.ReleaseTrack{{Title: "One"}, {Title: "Two"}}},
		{ID: "r2", Title: "Second", Artist: "B"},
	}
}

type metaRig struct {
	*rig
	src   *fakeSource
	cache *fakeCache
	sub   *Subscription
}

func newMetaRig(t *testing.T, src *fakeSource, cache *fakeCache) *metaRig {
	t.Helper()
	m := &metaRig{rig: &rig{audio: newFakeAudio(), drive: &fakeDrive{}, store: &memStore{level: 70}}, src: src, cache: cache}
	m.drive.set(discOf("d1", 2), nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m.svc = New(m.audio, m.drive, m.store, Config{}, func(int) int { return 0 }, logger, WithMetadata(src, cache))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.svc.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	m.sub = m.svc.Subscribe()
	m.svc.SetTopics(m.sub, TopicDisc)
	return m
}

func (m *metaRig) waitDisc(t *testing.T, ok func(domain.Disc) bool) domain.Disc {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		if d, has := m.svc.Disc(); has && ok(d) {
			return d
		}
		select {
		case <-m.sub.Ready():
		case <-timeout:
			d, _ := m.svc.Disc()
			t.Fatalf("disc never reached the wanted state, last meta = %+v", d.Meta)
		}
	}
}

func hasCover(d domain.Disc) bool { return d.Meta.HasCover }

func TestDiscGetsNamesAndCoverAfterPlayReadsIt(t *testing.T) {
	src := &fakeSource{releases: twoReleases(), covers: map[string][]byte{"r1": []byte("img1")}}
	m := newMetaRig(t, src, newFakeCache())

	if _, err := m.svc.Play(0); err != nil {
		t.Fatalf("Play error = %v, want nil", err)
	}
	d := m.waitDisc(t, hasCover)

	if d.Meta.Status != domain.MetaFound || d.Meta.Releases[d.Meta.Selected].ID != "r1" {
		t.Errorf("meta = %+v, want found with release r1", d.Meta)
	}
	img, err := m.svc.Cover()
	if err != nil || string(img) != "img1" {
		t.Errorf("Cover() = %q, %v, want img1", img, err)
	}
	if got := m.cache.chosen("d1"); got != "r1" {
		t.Errorf("cached choice = %q, want r1", got)
	}
}

func TestCachedAnswerSkipsTheNetworkLookup(t *testing.T) {
	src := &fakeSource{covers: map[string][]byte{"r2": []byte("img2")}}
	cache := newFakeCache()
	cache.Save("d1", twoReleases(), "r2")
	m := newMetaRig(t, src, cache)

	m.svc.Play(0)
	d := m.waitDisc(t, hasCover)

	if d.Meta.Selected != 1 {
		t.Errorf("Selected = %d, want 1 (the cached choice)", d.Meta.Selected)
	}
	if src.lookups != 0 {
		t.Errorf("lookups = %d, want 0", src.lookups)
	}
}

func TestCachedNoCoverIsNotFetchedAgain(t *testing.T) {
	src := &fakeSource{covers: map[string][]byte{"r1": []byte("img1")}}
	cache := newFakeCache()
	cache.Save("d1", twoReleases(), "r1")
	cache.SaveCover("r1", nil)
	m := newMetaRig(t, src, cache)
	m.svc.Play(0)
	d := m.waitDisc(t, func(d domain.Disc) bool { return d.Meta.Status == domain.MetaFound })

	m.svc.resolve(context.Background(), d)

	if len(src.fetched) != 0 {
		t.Errorf("cover fetches = %v, want none", src.fetched)
	}
	if _, err := m.svc.Cover(); !errors.Is(err, domain.ErrNoCover) {
		t.Errorf("Cover() error = %v, want ErrNoCover", err)
	}
}

func TestNoMatchGivesNoneAndFailureGivesFailed(t *testing.T) {
	cases := []struct {
		name string
		src  *fakeSource
		want domain.MetaStatus
	}{
		{"no match", &fakeSource{}, domain.MetaNone},
		{"network error", &fakeSource{err: errors.New("offline")}, domain.MetaFailed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newMetaRig(t, c.src, newFakeCache())

			st, err := m.svc.Play(0)
			d := m.waitDisc(t, func(d domain.Disc) bool { return d.Meta.Status == c.want })

			if err != nil || st.Status != domain.StatusLoading {
				t.Errorf("Play = %v, %v, want loading and no error", st.Status, err)
			}
			if _, err := m.svc.Cover(); !errors.Is(err, domain.ErrNoCover) {
				t.Errorf("Cover() error = %v, want ErrNoCover", err)
			}
			_ = d
		})
	}
}

func TestSelectReleaseChangesNamesCoverAndTheSavedChoice(t *testing.T) {
	src := &fakeSource{releases: twoReleases(), covers: map[string][]byte{"r1": []byte("img1"), "r2": []byte("img2")}}
	m := newMetaRig(t, src, newFakeCache())
	m.svc.Play(0)
	m.waitDisc(t, hasCover)

	d, err := m.svc.SelectRelease("r2")

	if err != nil || d.Meta.Selected != 1 || d.Meta.HasCover {
		t.Fatalf("SelectRelease = selected %d, cover %v, %v, want 1, false, nil", d.Meta.Selected, d.Meta.HasCover, err)
	}
	m.waitDisc(t, func(d domain.Disc) bool { return d.Meta.Selected == 1 && d.Meta.HasCover })
	if img, _ := m.svc.Cover(); string(img) != "img2" {
		t.Errorf("Cover() = %q, want img2", img)
	}
	if got := m.cache.chosen("d1"); got != "r2" {
		t.Errorf("cached choice = %q, want r2", got)
	}
}

func TestSelectReleaseRefusesWhatCannotBeChosen(t *testing.T) {
	src := &fakeSource{releases: twoReleases()}
	m := newMetaRig(t, src, newFakeCache())

	_, noDisc := m.svc.SelectRelease("r1")
	m.svc.Play(0)
	m.waitDisc(t, func(d domain.Disc) bool { return d.Meta.Status == domain.MetaFound })
	_, unknown := m.svc.SelectRelease("nope")

	wantErr(t, "select without disc", noDisc, domain.ErrNoDisc)
	wantErr(t, "select unknown release", unknown, domain.ErrNoRelease)
}

func TestWithoutMetadataTheDiscHasNoneAndNothingCanBeSelected(t *testing.T) {
	r := newRig(discOf("a", 2), nil)

	r.svc.Play(0)
	d, _ := r.svc.Disc()
	_, selErr := r.svc.SelectRelease("r1")
	_, coverErr := r.svc.Cover()

	if d.Meta.Status != domain.MetaNone {
		t.Errorf("status = %v, want none", d.Meta.Status)
	}
	wantErr(t, "select", selErr, domain.ErrNoRelease)
	wantErr(t, "cover", coverErr, domain.ErrNoCover)
}
