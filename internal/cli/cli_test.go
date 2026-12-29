package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const stateJSON = `{"status":"playing","track":3,"position_ms":83000,"volume":80,"shuffle":true,"drive":"ready","disc_id":"d41d","error":null}`

type request struct {
	Cmd  string
	Args map[string]any
}

type fake struct {
	path   string
	events []string
	mu     sync.Mutex
	got    []request
}

func (f *fake) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.got...)
}

// startFake serves one connection. handle returns the tail of the reply for a
// request (for example `"ok":true,"result":{}`) and may write extra lines.
func startFake(t *testing.T, handle func(r request, w net.Conn) string) *fake {
	t.Helper()
	dir, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fake{path: filepath.Join(dir, "s.sock")}
	ln, err := net.Listen("unix", f.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			var raw struct {
				ID   string
				Cmd  string
				Args map[string]any
			}
			json.Unmarshal(sc.Bytes(), &raw)
			r := request{Cmd: raw.Cmd, Args: raw.Args}
			f.mu.Lock()
			f.got = append(f.got, r)
			f.mu.Unlock()
			tail := handle(r, c)
			fmt.Fprintf(c, `{"v":1,"id":%q,%s}`+"\n", raw.ID, tail)
			if r.Cmd == "subscribe" && len(f.events) > 0 {
				for _, e := range f.events {
					fmt.Fprintln(c, e)
				}
				return
			}
		}
	}()
	return f
}

func okState(request, net.Conn) string {
	return `"ok":true,"result":` + stateJSON
}

type result struct {
	code        int
	stdout, err string
}

func run(args []string, env map[string]string) result {
	return runTyping("", args, env)
}

func runTyping(input string, args []string, env map[string]string) result {
	var out, errb bytes.Buffer
	code := Run(args, strings.NewReader(input), &out, &errb, func(k string) string { return env[k] })
	return result{code: code, stdout: out.String(), err: errb.String()}
}

func TestStatusPrintsTheState(t *testing.T) {
	f := startFake(t, okState)

	r := run([]string{"-socket", f.path, "status"}, nil)

	if r.code != 0 {
		t.Fatalf("exit = %d, stderr %q, want 0", r.code, r.err)
	}
	for _, want := range []string{"status    playing", "track     3", "position  01:23", "volume    80", "shuffle   on", "drive     ready", "disc      d41d", "error     -"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output %q lacks %q", r.stdout, want)
		}
	}
	if got := f.requests(); len(got) != 1 || got[0].Cmd != "player.state" {
		t.Errorf("requests = %+v, want one player.state", got)
	}
}

func TestPlayWithATrackSendsIt(t *testing.T) {
	f := startFake(t, okState)

	r := run([]string{"-socket", f.path, "play", "3"}, nil)

	got := f.requests()
	if r.code != 0 || len(got) != 1 || got[0].Cmd != "player.play" || got[0].Args["track"] != float64(3) {
		t.Errorf("exit %d requests %+v, want player.play with track 3", r.code, got)
	}
}

func TestPlayWithoutATrackSendsNoArgs(t *testing.T) {
	f := startFake(t, okState)

	run([]string{"-socket", f.path, "play"}, nil)

	if got := f.requests(); len(got) != 1 || got[0].Args != nil {
		t.Errorf("requests = %+v, want player.play without args", got)
	}
}

func TestSimpleCommandsSendTheirProtocolNames(t *testing.T) {
	cases := map[string]string{
		"pause": "player.pause", "stop": "player.stop", "next": "player.next",
		"prev": "player.prev", "status": "player.state",
	}
	for name, proto := range cases {
		f := startFake(t, okState)

		r := run([]string{"-socket", f.path, name}, nil)

		if got := f.requests(); r.code != 0 || len(got) != 1 || got[0].Cmd != proto {
			t.Errorf("%s: exit %d requests %+v, want %s", name, r.code, got, proto)
		}
	}
}

func TestVolumeAndShuffleSendTheirValues(t *testing.T) {
	f := startFake(t, okState)
	run([]string{"-socket", f.path, "volume", "40"}, nil)
	if got := f.requests(); len(got) != 1 || got[0].Cmd != "player.volume" || got[0].Args["level"] != float64(40) {
		t.Errorf("volume requests = %+v", got)
	}

	f = startFake(t, okState)
	run([]string{"-socket", f.path, "shuffle", "off"}, nil)
	if got := f.requests(); len(got) != 1 || got[0].Cmd != "player.shuffle" || got[0].Args["enabled"] != false {
		t.Errorf("shuffle requests = %+v", got)
	}

	f = startFake(t, okState)
	run([]string{"-socket", f.path, "shuffle", "ON"}, nil)
	if got := f.requests(); len(got) != 1 || got[0].Args["enabled"] != true {
		t.Errorf("shuffle ON requests = %+v", got)
	}
}

func TestWrongUsageExitsWithTwoAndNeverConnects(t *testing.T) {
	cases := [][]string{
		{},
		{"nope"},
		{"play", "x"},
		{"play", "0"},
		{"play", "1", "2"},
		{"volume"},
		{"volume", "loud"},
		{"volume", "101"},
		{"volume", "-1"},
		{"shuffle"},
		{"shuffle", "maybe"},
		{"status", "extra"},
		{"watch", "extra"},
	}
	for _, c := range cases {
		args := append([]string{"-socket", filepath.Join(t.TempDir(), "none.sock")}, c...)

		r := run(args, nil)

		if r.code != 2 {
			t.Errorf("%v: exit = %d, want 2 (stderr %q)", c, r.code, r.err)
		}
		if strings.Contains(r.err, "cannot connect") {
			t.Errorf("%v: tried to connect, want a usage error first", c)
		}
	}
}

func TestStatusWithExtraArgumentsIsAUsageError(t *testing.T) {
	r := run([]string{"-socket", "/x", "status", "extra"}, nil)

	if r.code != 2 {
		t.Errorf("exit = %d, want 2", r.code)
	}
}

func TestAServiceErrorPrintsCodeAndMessageAndExitsWithOne(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":false,"error":{"code":"no_disc","message":"no disc in the drive"}`
	})

	r := run([]string{"-socket", f.path, "play"}, nil)

	if r.code != 1 || !strings.Contains(r.err, "no_disc: no disc in the drive") || r.stdout != "" {
		t.Errorf("exit %d stdout %q stderr %q, want 1 and the error on stderr", r.code, r.stdout, r.err)
	}
}

func TestJSONFlagPrintsTheRawResult(t *testing.T) {
	f := startFake(t, okState)

	r := run([]string{"-socket", f.path, "-json", "status"}, nil)

	if r.code != 0 || strings.TrimSpace(r.stdout) != stateJSON {
		t.Errorf("exit %d stdout %q, want the raw state", r.code, r.stdout)
	}
}

func TestMissingServiceSaysSoAndExitsWithOne(t *testing.T) {
	r := run([]string{"-socket", filepath.Join(t.TempDir(), "none.sock"), "status"}, nil)

	if r.code != 1 || !strings.Contains(r.err, "cannot connect") || !strings.Contains(r.err, "lumadeckd running") {
		t.Errorf("exit %d stderr %q, want a cannot connect hint", r.code, r.err)
	}
}

func TestSocketPathOrder(t *testing.T) {
	f := startFake(t, okState)

	fromEnv := run([]string{"status"}, map[string]string{"LUMADECK_SOCKET": f.path, "XDG_RUNTIME_DIR": "/nowhere"})
	if fromEnv.code != 0 {
		t.Errorf("LUMADECK_SOCKET: exit %d stderr %q, want 0", fromEnv.code, fromEnv.err)
	}

	got, err := socketPath("", func(k string) string { return map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}[k] })
	if err != nil || filepath.ToSlash(got) != "/run/user/1000/lumadeck/player.sock" {
		t.Errorf("socketPath = %q, %v, want the runtime dir default", got, err)
	}

	none := run([]string{"status"}, nil)
	if none.code != 2 || !strings.Contains(none.err, "no socket path") {
		t.Errorf("exit %d stderr %q, want a usage error about the socket", none.code, none.err)
	}
}

func TestDiscPrintsTheTracks(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":true,"result":{"disc_id":"d1","tracks":[` +
			`{"number":1,"length_ms":229000,"title":"Track 1","artist":null},` +
			`{"number":2,"length_ms":286000,"title":"Track 2","artist":null}],` +
			`"album":null,"metadata":"none","candidates":[],"has_cover":false}`
	})

	r := run([]string{"-socket", f.path, "disc"}, nil)

	for _, want := range []string{"disc      d1", "metadata  none", "  1  03:49  Track 1", "  2  04:46  Track 2"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output %q lacks %q", r.stdout, want)
		}
	}
}

func TestEjectSaysEjected(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string { return `"ok":true,"result":{}` })

	r := run([]string{"-socket", f.path, "eject"}, nil)

	if got := f.requests(); r.code != 0 || r.stdout != "ejected\n" || got[0].Cmd != "drive.eject" {
		t.Errorf("exit %d stdout %q requests %+v", r.code, r.stdout, got)
	}
}

func TestStateErrorIsShown(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":true,"result":{"status":"stopped","track":null,"position_ms":0,"volume":50,"shuffle":false,"drive":"lost","disc_id":null,"error":{"code":"drive_lost","message":"drive lost"}}`
	})

	r := run([]string{"-socket", f.path, "status"}, nil)

	if !strings.Contains(r.stdout, "error     drive_lost: drive lost") || !strings.Contains(r.stdout, "track     -") {
		t.Errorf("output %q, want the drive_lost error and no track", r.stdout)
	}
}

func TestWatchSubscribesPrintsEventsAndEndsWhenTheServiceCloses(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string { return `"ok":true,"result":{}` })
	f.events = []string{
		`{"v":1,"event":"state","data":` + stateJSON + `}`,
		`{"v":1,"event":"position","data":{"track":3,"position_ms":84000}}`,
		`{"v":1,"event":"disc","data":{"disc_id":null,"tracks":[],"album":null,"metadata":"none","candidates":[],"has_cover":false}}`,
	}

	r := run([]string{"-socket", f.path, "watch"}, nil)

	if r.code != 1 || !strings.Contains(r.err, "connection closed") {
		t.Errorf("exit %d stderr %q, want 1 and connection closed", r.code, r.err)
	}
	for _, want := range []string{"state     playing track 3 volume 80 shuffle on drive ready", "position  track 3 01:24", "disc      none"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output %q lacks %q", r.stdout, want)
		}
	}
	if got := f.requests(); len(got) != 1 || got[0].Cmd != "subscribe" {
		t.Errorf("requests = %+v, want one subscribe", got)
	}
}

func TestWatchJSONPrintsTheRawEventLines(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string { return `"ok":true,"result":{}` })
	f.events = []string{`{"v":1,"event":"position","data":{"track":1,"position_ms":1000}}`}

	r := run([]string{"-socket", f.path, "-json", "watch"}, nil)

	if !strings.Contains(r.stdout, `{"v":1,"event":"position","data":{"track":1,"position_ms":1000}}`) {
		t.Errorf("output %q, want the raw event line", r.stdout)
	}
}

func TestHelpExitsWithZero(t *testing.T) {
	r := run([]string{"-h"}, nil)

	if r.code != 0 || !strings.Contains(r.err, "commands:") {
		t.Errorf("exit %d stderr %q, want 0 and the command list", r.code, r.err)
	}
}

func TestDiscPrintsAlbumCoverAndOtherReleases(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":true,"result":{"disc_id":"d1","tracks":[{"number":1,"length_ms":229000,"title":"One","artist":"Band"}],` +
			`"album":{"release":"r1","title":"First","artist":"Band","year":1999},"metadata":"found",` +
			`"candidates":[{"release":"r1","title":"First","artist":"Band","year":1999},{"release":"r2","title":"Second","artist":"Other","year":null}],"has_cover":true}`
	})

	r := run([]string{"-socket", f.path, "disc"}, nil)

	for _, want := range []string{"album     First, Band", "cover     yes", "  1  03:49  One", "release   r2  Second, Other"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output %q lacks %q", r.stdout, want)
		}
	}
}

func TestSelectSendsTheReleaseAndNeedsExactlyOne(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":true,"result":{"disc_id":"d1","tracks":[],"album":null,"metadata":"found","candidates":[],"has_cover":false}`
	})

	r := run([]string{"-socket", f.path, "select", "r2"}, nil)
	bad := run([]string{"-socket", f.path, "select"}, nil)

	if got := f.requests(); r.code != 0 || len(got) != 1 || got[0].Cmd != "disc.select" || got[0].Args["release"] != "r2" {
		t.Errorf("exit %d requests %+v, want one disc.select for r2", r.code, got)
	}
	if bad.code != 2 {
		t.Errorf("select without id exit = %d, want 2", bad.code)
	}
}

func TestCoverSavesTheImageToTheFile(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":true,"result":{"mime":"image/png","data":"iVBORw0K"}`
	})
	path := filepath.Join(t.TempDir(), "cover.png")

	r := run([]string{"-socket", f.path, "cover", path}, nil)

	got, err := os.ReadFile(path)
	if r.code != 0 || err != nil || string(got) != "\x89PNG\r\n" {
		t.Errorf("exit %d, file %q, %v, want 0 and the decoded bytes", r.code, got, err)
	}
	if !strings.Contains(r.stdout, "saved image/png, 6 bytes") {
		t.Errorf("stdout = %q, want a saved line", r.stdout)
	}
}

func TestCoverWritesNoFileWhenThereIsNoCover(t *testing.T) {
	f := startFake(t, func(request, net.Conn) string {
		return `"ok":false,"error":{"code":"no_cover","message":"no cover for this disc"}`
	})
	path := filepath.Join(t.TempDir(), "cover.png")

	r := run([]string{"-socket", f.path, "cover", path}, nil)

	if _, err := os.Stat(path); r.code != 1 || err == nil || !strings.Contains(r.err, "no_cover") {
		t.Errorf("exit %d stderr %q stat %v, want 1, no_cover and no file", r.code, r.err, err)
	}
	if bad := run([]string{"-socket", f.path, "cover"}, nil); bad.code != 2 {
		t.Errorf("cover without a file exit = %d, want 2", bad.code)
	}
}
