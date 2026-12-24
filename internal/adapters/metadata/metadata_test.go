package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

var png = []byte("\x89PNG\r\n\x1a\n0000000000000000")

func testDisc() domain.Disc {
	return domain.Disc{ID: "d", Tracks: []domain.Track{
		{Number: 1, Start: 0, Sectors: 1000},
		{Number: 2, Start: 1000, Sectors: 2000},
	}}
}

const lookupJSON = `{"releases":[
 {"id":"aaaa-1","title":"Album","date":"1999-05-01",
  "artist-credit":[{"name":"Band","joinphrase":" & "},{"name":"Guest","joinphrase":""}],
  "media":[{"tracks":[{"title":"Bonus","artist-credit":[{"name":"X","joinphrase":""}]}]},
           {"tracks":[{"title":"One","artist-credit":[{"name":"Band","joinphrase":""}]},{"title":"Two","artist-credit":[]}]}]},
 {"id":"bbbb-2","title":"Other","date":"","artist-credit":[],"media":[]},
 {"id":"../evil","title":"Bad id","media":[]}
]}`

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient("lumadeck-test/1 ( contact )", 100)
	c.mbURL, c.caaURL, c.gap = srv.URL, srv.URL, 0
	return c
}

func TestLookupSendsTheTableAndReadsReleases(t *testing.T) {
	var gotQuery, gotAgent string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotAgent = r.URL.RawQuery, r.Header.Get("User-Agent")
		w.Write([]byte(lookupJSON))
	})

	got, err := c.Lookup(context.Background(), testDisc())

	if err != nil {
		t.Fatalf("Lookup error = %v, want nil", err)
	}
	if !strings.Contains(gotQuery, "toc=1+2+3150+150+1150") {
		t.Errorf("query = %q, want toc=1+2+3150+150+1150 with plus signs", gotQuery)
	}
	if gotAgent != "lumadeck-test/1 ( contact )" {
		t.Errorf("User-Agent = %q, want the client agent", gotAgent)
	}
	want := []domain.Release{
		{ID: "aaaa-1", Title: "Album", Artist: "Band & Guest", Year: 1999,
			Tracks: []domain.ReleaseTrack{{Title: "One", Artist: "Band"}, {Title: "Two"}}},
		{ID: "bbbb-2", Title: "Other"},
	}
	if len(got) != 2 || got[0].Title != want[0].Title || got[0].Artist != want[0].Artist || got[0].Year != 1999 ||
		!slices.Equal(got[0].Tracks, want[0].Tracks) || got[1].ID != "bbbb-2" || got[1].Year != 0 || len(got[1].Tracks) != 0 {
		t.Errorf("Lookup = %+v, want %+v", got, want)
	}
}

func TestLookupAnswers(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantNil bool
		wantErr bool
	}{
		{"unknown disc", http.StatusNotFound, `{"error":"Not found"}`, true, false},
		{"rate limited", http.StatusServiceUnavailable, ``, false, true},
		{"broken json", http.StatusOK, `{"releases":[`, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})

			got, err := c.Lookup(context.Background(), testDisc())

			if (err != nil) != tc.wantErr || (tc.wantNil && got != nil) {
				t.Errorf("Lookup = %v, %v, want error %v, nil result %v", got, err, tc.wantErr, tc.wantNil)
			}
		})
	}
}

func TestLookupWaitsBetweenRequests(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"releases":[]}`)) })
	c.gap = 40 * time.Millisecond

	start := time.Now()
	c.Lookup(context.Background(), testDisc())
	c.Lookup(context.Background(), testDisc())

	if got := time.Since(start); got < 40*time.Millisecond {
		t.Errorf("two lookups took %v, want at least the 40ms gap", got)
	}
}

func TestLookupStopsWaitingWhenTheContextEnds(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"releases":[]}`)) })
	c.gap = time.Hour
	c.Lookup(context.Background(), testDisc())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.Lookup(ctx, testDisc())

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Lookup error = %v, want context.Canceled", err)
	}
}

func TestCover(t *testing.T) {
	cases := []struct {
		name    string
		release string
		status  int
		body    []byte
		want    error
	}{
		{"image", "aaaa-1", 200, png, nil},
		{"no cover", "aaaa-1", 404, nil, domain.ErrNoCover},
		{"too big", "aaaa-1", 200, append(slices.Clone(png), make([]byte, 100)...), domain.ErrNoCover},
		{"not an image", "aaaa-1", 200, []byte("<html>no</html>"), domain.ErrNoCover},
		{"bad release id", "../x", 200, png, domain.ErrNoCover},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var path string
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				path = r.URL.Path
				w.WriteHeader(tc.status)
				w.Write(tc.body)
			})

			got, err := c.Cover(context.Background(), tc.release)

			if !errors.Is(err, tc.want) || (tc.want == nil && string(got) != string(png)) {
				t.Errorf("Cover(%q) = %d bytes, %v, want error %v", tc.release, len(got), err, tc.want)
			}
			if tc.release == "aaaa-1" && path != "/release/aaaa-1/front-500" {
				t.Errorf("path = %q, want /release/aaaa-1/front-500", path)
			}
		})
	}
}

func TestCoverFollowsARedirect(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			w.Write(png)
			return
		}
		http.Redirect(w, r, "/image", http.StatusTemporaryRedirect)
	})

	got, err := c.Cover(context.Background(), "aaaa-1")

	if err != nil || string(got) != string(png) {
		t.Errorf("Cover = %d bytes, %v, want the image", len(got), err)
	}
}

func TestCacheKeepsReleasesChoiceAndCovers(t *testing.T) {
	c := NewCache(filepath.Join(t.TempDir(), "meta"), 5)
	rels := []domain.Release{{ID: "r1", Title: "T", Tracks: []domain.ReleaseTrack{{Title: "One"}}}, {ID: "r2"}}

	if _, _, ok := c.Load("d1"); ok {
		t.Fatal("Load on an empty cache = ok, want miss")
	}
	if err := c.Save("d1", rels, "r2"); err != nil {
		t.Fatalf("Save error = %v", err)
	}
	got, sel, ok := c.Load("d1")
	if !ok || sel != "r2" || len(got) != 2 || got[0].Tracks[0].Title != "One" {
		t.Errorf("Load = %+v, %q, %v, want the saved releases and r2", got, sel, ok)
	}

	if err := c.SaveCover("r1", nil); err != nil {
		t.Fatalf("SaveCover error = %v", err)
	}
	if data, ok := c.LoadCover("r1"); !ok || len(data) != 0 {
		t.Errorf("LoadCover = %d bytes, %v, want an empty hit", len(data), ok)
	}
	if _, ok := c.LoadCover("r2"); ok {
		t.Error("LoadCover for an unknown release = hit, want miss")
	}
}

func TestCacheRefusesKeysThatLeaveTheDirectory(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(filepath.Join(dir, "meta"), 5)

	err := c.Save("../escape", nil, "")

	if err == nil {
		t.Error("Save with a bad key error = nil, want an error")
	}
	if _, _, ok := c.Load("../escape"); ok {
		t.Error("Load with a bad key = hit, want miss")
	}
}

func TestCacheDropsTheOldestFilesOverTheLimit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "meta")
	c := NewCache(dir, 2)
	base := time.Now().Add(-time.Hour)
	for i, id := range []string{"a1", "a2", "a3"} {
		if err := c.Save(id, []domain.Release{{ID: "r"}}, "r"); err != nil {
			t.Fatalf("Save(%s) error = %v", id, err)
		}
		os.Chtimes(filepath.Join(dir, id+".json"), base.Add(time.Duration(i)*time.Minute), base.Add(time.Duration(i)*time.Minute))
	}
	c.Save("a4", []domain.Release{{ID: "r"}}, "r")

	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	slices.Sort(left)
	if want := []string{"a3.json", "a4.json"}; !slices.Equal(left, want) {
		t.Errorf("files = %v, want %v", left, want)
	}
}
