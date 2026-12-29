package server

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/adapters/filestate"
	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

func TestLibraryDeleteStopsThePlayingSong(t *testing.T) {
	svc := app.New(&fakeAudio{}, &fakeDrive{}, filestate.New(filepath.Join(t.TempDir(), "s.json")), app.Config{}, nil, slog.Default())
	s := New(svc, Options{Library: fixedLibrary{{Path: "Album/1.flac"}}}, nil)
	send := func(cmd, args string) string {
		line, _ := s.dispatch([]byte(`{"v":1,"id":"1","cmd":"`+cmd+`","args":`+args+`}`), nil)
		return string(line)
	}

	if got := send("library.play", `{"paths":["Album/1.flac"],"index":1}`); !strings.Contains(got, protocol.CodeInvalidArgs) {
		t.Errorf("play past the list = %s, want invalid_args", got)
	}
	send("library.play", `{"paths":["Album/1.flac"]}`)
	if st := svc.State(); st.Path != "Album/1.flac" {
		t.Fatalf("path = %q, want the song", st.Path)
	}
	if got := send("library.delete", `{"paths":[]}`); !strings.Contains(got, protocol.CodeInvalidArgs) {
		t.Errorf("delete of nothing = %s, want invalid_args", got)
	}
	if got := send("library.delete", `{"paths":["Album"]}`); !strings.Contains(got, `"ok":true`) {
		t.Errorf("delete = %s, want ok", got)
	}
	if st := svc.State(); st.Status != domain.StatusStopped {
		t.Errorf("status = %v, want stopped", st.Status)
	}
}
