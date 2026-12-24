package client

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

type script func(id, cmd string, c net.Conn)

func serve(t *testing.T, s script) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "lm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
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
			var req struct{ ID, Cmd string }
			json.Unmarshal(sc.Bytes(), &req)
			s(req.ID, req.Cmd, c)
		}
	}()
	return path
}

func reply(c net.Conn, id, rest string) {
	fmt.Fprintf(c, `{"v":1,"id":%q,%s}`+"\n", id, rest)
}

func dial(t *testing.T, path string, timeout time.Duration) *Client {
	t.Helper()
	c, err := Dial(path, timeout)
	if err != nil {
		t.Fatalf("Dial error = %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestCallDecodesTheResult(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) {
		reply(c, id, `"ok":true,"result":{"volume":42}`)
	})
	var out struct{ Volume int }

	err := dial(t, path, time.Second).Call("player.state", nil, &out)

	if err != nil || out.Volume != 42 {
		t.Errorf("Call = %v with volume %d, want nil and 42", err, out.Volume)
	}
}

func TestCallReturnsAProtocolErrorForAFailedReply(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) {
		reply(c, id, `"ok":false,"error":{"code":"no_disc","message":"no disc"}`)
	})

	err := dial(t, path, time.Second).Call("player.play", nil, nil)

	var perr *protocol.Error
	if !errors.As(err, &perr) || perr.Code != protocol.CodeNoDisc {
		t.Errorf("Call error = %v, want a no_disc protocol error", err)
	}
}

func TestCallSkipsEventsAndFindsItsOwnReply(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) {
		fmt.Fprintln(c, `{"v":1,"event":"state","data":{}}`)
		reply(c, "other", `"ok":true,"result":{}`)
		reply(c, id, `"ok":true,"result":{"found":true}`)
	})
	var out struct{ Found bool }

	err := dial(t, path, time.Second).Call("x", nil, &out)

	if err != nil || !out.Found {
		t.Errorf("Call = %v found %v, want nil and true", err, out.Found)
	}
}

func TestCallUsesAFreshIDEachTime(t *testing.T) {
	var ids []string
	path := serve(t, func(id, cmd string, c net.Conn) {
		ids = append(ids, id)
		reply(c, id, `"ok":true,"result":{}`)
	})
	c := dial(t, path, time.Second)

	c.Call("a", nil, nil)
	c.Call("b", nil, nil)

	if len(ids) != 2 || ids[0] == ids[1] {
		t.Errorf("ids = %v, want two different ids", ids)
	}
}

func TestCallReportsABadRequestReplyWithoutAnID(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) {
		fmt.Fprintln(c, `{"v":1,"id":null,"ok":false,"error":{"code":"bad_request","message":"x"}}`)
	})

	err := dial(t, path, time.Second).Call("x", nil, nil)

	var perr *protocol.Error
	if !errors.As(err, &perr) || perr.Code != protocol.CodeBadRequest {
		t.Errorf("Call error = %v, want bad_request", err)
	}
}

func TestCallTimesOutWhenTheServiceIsSilent(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) {})

	start := time.Now()
	err := dial(t, path, 150*time.Millisecond).Call("x", nil, nil)

	if err == nil {
		t.Fatal("Call error = nil, want a timeout")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("Call took %v, want about 150ms", took)
	}
}

func TestCallReportsAClosedConnection(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) { c.Close() })

	err := dial(t, path, time.Second).Call("x", nil, nil)

	if err == nil {
		t.Error("Call error = nil, want a connection error")
	}
}

func TestNextReturnsEventsWithTheirRawLine(t *testing.T) {
	path := serve(t, func(id, cmd string, c net.Conn) {
		reply(c, id, `"ok":true,"result":{}`)
		fmt.Fprintln(c, `{"v":1,"event":"position","data":{"track":1,"position_ms":5}}`)
	})
	c := dial(t, path, time.Second)
	c.Call("subscribe", nil, nil)

	m, raw, err := c.Next()

	if err != nil || m.Event != "position" || !strings.Contains(string(raw), `"position_ms":5`) {
		t.Errorf("Next = %+v %s %v, want the position event", m, raw, err)
	}
}

func TestDialFailsWhenNothingListens(t *testing.T) {
	if _, err := Dial(filepath.Join(t.TempDir(), "none.sock"), 200*time.Millisecond); err == nil {
		t.Error("Dial error = nil, want an error")
	}
}
