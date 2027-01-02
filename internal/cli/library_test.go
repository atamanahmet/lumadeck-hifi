package cli

import (
	"net"
	"strings"
	"testing"
)

func song(path string) string {
	return `{"path":"` + path + `","title":"t","plays":2,"length_ms":61000}`
}

func TestSongsReadsEveryPageAndStartsOverWhenTheLibraryChanges(t *testing.T) {
	calls := 0
	f := startFake(t, func(r request, _ net.Conn) string {
		calls++
		switch {
		case calls == 1:
			return `"ok":true,"result":{"songs":[` + song("old.flac") + `],"total":2,"revision":1}`
		case r.Args["offset"] == float64(0):
			return `"ok":true,"result":{"songs":[` + song("a.flac") + `],"total":2,"revision":2}`
		}
		return `"ok":true,"result":{"songs":[` + song("b.flac") + `],"total":2,"revision":2}`
	})

	r := run([]string{"-socket", f.path, "songs"}, nil)

	if want := "   2  01:01  a.flac\n   2  01:01  b.flac\n"; r.code != 0 || r.stdout != want {
		t.Errorf("songs = %d %q %q, want %q", r.code, r.stdout, r.err, want)
	}
}

func TestDeleteAsksFirst(t *testing.T) {
	cases := []struct {
		input string
		flags []string
		sent  bool
	}{
		{input: "", sent: false},
		{input: "\n", sent: false},
		{input: "n\n", sent: false},
		{input: "Y\n", sent: true},
		{input: "yes", sent: true},
		{flags: []string{"-yes"}, sent: true},
	}
	for _, c := range cases {
		f := startFake(t, func(request, net.Conn) string { return `"ok":true,"result":{}` })
		args := append([]string{"-socket", f.path}, c.flags...)

		r := runTyping(c.input, append(args, "delete", "Album"), nil)

		got := f.requests()
		sent := len(got) == 1 && got[0].Cmd == "library.delete"
		if sent != c.sent || (r.code == 0) != c.sent {
			t.Errorf("input %q flags %v: exit %d, requests %v, want sent %v", c.input, c.flags, r.code, got, c.sent)
		}
		if len(c.flags) == 0 && !strings.Contains(r.err, "Album") {
			t.Errorf("question %q does not name the path", r.err)
		}
	}
}

func TestPlayFilesSendsThePathsAndPlaylistPrintsThem(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string { return `"ok":true,"result":{"paths":["My Album/1.flac","b.flac"]}` })

	r := run([]string{"-socket", f.path, "playlist-add", "My Album/1.flac", "b.flac"}, nil)

	if r.code != 0 || r.stdout != "My Album/1.flac\nb.flac\n" {
		t.Errorf("playlist-add = %d %q %q", r.code, r.stdout, r.err)
	}
	got := f.requests()
	if len(got) != 1 || got[0].Cmd != "playlist.add" || len(got[0].Args["paths"].([]any)) != 2 {
		t.Errorf("requests = %+v, want playlist.add with 2 paths", got)
	}
	if r := run([]string{"-socket", f.path, "play-files"}, nil); r.code != 2 {
		t.Errorf("play-files with no path exit = %d, want 2", r.code)
	}
}

func TestAllLyricsGoesOnAfterAFailedSong(t *testing.T) {
	f := startFake(t, func(r request, _ net.Conn) string {
		switch {
		case r.Args["path"] == "a.flac":
			return `"ok":false,"error":{"code":"no_network","message":"down"}`
		case r.Args["path"] == "b.flac":
			return `"ok":true,"result":{"lines":[{"ms":0,"text":"x"}]}`
		}
		return `"ok":true,"result":{"songs":[` + song("a.flac") + `,` + song("b.flac") + `],"total":2,"revision":1}`
	})

	r := run([]string{"-socket", f.path, "lyrics-all"}, nil)

	if r.code == 0 || !strings.Contains(r.stdout, "lyrics for 1 of 2 songs") || !strings.Contains(r.err, "a.flac") {
		t.Errorf("lyrics-all = %d %q %q, want the second song done and the first named", r.code, r.stdout, r.err)
	}
}
