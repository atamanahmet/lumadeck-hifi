package server

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/filestate"
	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/m3u"
	"github.com/atamanahmet/lumadeck-hifi/internal/app"
)

func TestPlaylistAndCountsSurviveARestartAndForgetDeletedSongs(t *testing.T) {
	dir := t.TempDir()
	countsFile := filepath.Join(dir, "plays.json")
	start := func() (func(cmd, args string) string, *app.Plays) {
		log := slog.Default()
		svc := app.New(&fakeAudio{}, &fakeDrive{}, filestate.New(filepath.Join(dir, "s.json")), app.Config{}, nil, log)
		plays := app.NewPlays(filestate.NewPlays(countsFile), svc.PublishPlayed, log)
		s := New(svc, Options{
			Library:  fixedLibrary{{Path: "a.flac"}},
			Playlist: app.NewPlaylist(m3u.New(filepath.Join(dir, "Saved.m3u")), 1, svc.PublishPlaylist, log),
			Plays:    plays,
		}, nil)
		return func(cmd, args string) string {
			line, _ := s.dispatch([]byte(`{"v":1,"id":"1","cmd":"`+cmd+`","args":`+args+`}`), nil)
			return string(line)
		}, plays
	}
	send, plays := start()
	if got := send("playlist.get", `{}`); !strings.Contains(got, `"paths":[]`) {
		t.Errorf("new playlist = %s, want empty", got)
	}
	send("playlist.add", `{"paths":["a.flac"]}`)
	plays.Count("a.flac")

	send, _ = start()

	if got := send("playlist.get", `{}`); !strings.Contains(got, `"paths":["a.flac"]`) {
		t.Errorf("playlist after restart = %s", got)
	}
	if got := send("library.songs", `{}`); !strings.Contains(got, `"plays":1`) {
		t.Errorf("songs after restart = %s, want 1 play", got)
	}
	send("library.delete", `{"paths":["a.flac"]}`)
	if got := send("playlist.get", `{}`); !strings.Contains(got, `"paths":[]`) {
		t.Errorf("playlist after delete = %s, want empty", got)
	}
	if got := send("library.songs", `{}`); !strings.Contains(got, `"plays":0`) {
		t.Errorf("songs after delete = %s, want 0 plays", got)
	}

	if err := os.WriteFile(countsFile, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, plays = start()
	plays.Count("a.flac")
	if b, err := os.ReadFile(countsFile); err != nil || string(b) != "broken" {
		t.Errorf("unreadable counts file = %q, %v, want it kept", b, err)
	}
}
