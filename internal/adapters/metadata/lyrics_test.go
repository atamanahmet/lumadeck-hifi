package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

func TestLyricsTakesOnlyTimedLyricsOfAMatchingLength(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("track_name") == "busy":
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Path == "/api/get":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.Write([]byte(`[{"duration":300,"syncedLyrics":"[00:01.00]long"},{"duration":101,"syncedLyrics":null},{"duration":101.5,"syncedLyrics":"[00:01.00]right"}]`))
		}
	}))
	defer server.Close()
	c := NewLyricsClient("test")
	c.lrclib, c.gap = server.URL, 0
	song := domain.Song{Artist: "a", Title: "t", Length: 100 * time.Second}

	got, err := c.Lyrics(context.Background(), song)

	if err != nil || got != "[00:01.00]right" {
		t.Errorf("Lyrics = %q, %v, want the one of 101.5 s", got, err)
	}
	song.Length = 200 * time.Second
	if got, err := c.Lyrics(context.Background(), song); err != nil || got != "" {
		t.Errorf("Lyrics of another length = %q, %v, want none", got, err)
	}
	song.Title = "busy"
	if _, err := c.Lyrics(context.Background(), song); !errors.Is(err, domain.ErrLyricsBusy) {
		t.Errorf("Lyrics error = %v, want busy", err)
	}
}

func TestLyricsTakesTheClosestLengthWithinTenSeconds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`[{"duration":273,"syncedLyrics":"far"},{"duration":269,"syncedLyrics":"near"},{"duration":237,"syncedLyrics":"other cut"}]`))
	}))
	defer server.Close()
	c := NewLyricsClient("test")
	c.lrclib, c.gap = server.URL, 0

	for length, want := range map[time.Duration]string{265 * time.Second: "near", 272 * time.Second: "far", 250 * time.Second: ""} {
		got, err := c.Lyrics(context.Background(), domain.Song{Artist: "a", Title: "t", Length: length})
		if err != nil || got != want {
			t.Errorf("Lyrics for %v = %q, %v, want %q", length, got, err, want)
		}
	}
}

func TestLyricsSearchesWhenTheExactLookupHangs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			<-r.Context().Done()
			return
		}
		w.Write([]byte(`[{"duration":100,"syncedLyrics":"found"}]`))
	}))
	defer server.Close()
	c := NewLyricsClient("test")
	c.lrclib, c.gap, c.exactWait = server.URL, 0, 100*time.Millisecond

	got, err := c.Lyrics(context.Background(), domain.Song{Artist: "a", Title: "t", Length: 100 * time.Second})

	if err != nil || got != "found" {
		t.Errorf("Lyrics = %q, %v, want the searched one", got, err)
	}
}
