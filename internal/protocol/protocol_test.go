package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseRequestAcceptsValidLines(t *testing.T) {
	cases := []struct {
		name, line, id, cmd, args string
	}{
		{"with args", `{"v":1,"id":"7","cmd":"player.play","args":{"track":3}}`, "7", "player.play", `{"track":3}`},
		{"without args", `{"v":1,"id":"3","cmd":"player.next"}`, "3", "player.next", ``},
		{"unknown fields ignored", `{"v":1,"id":"4","cmd":"player.stop","extra":true}`, "4", "player.stop", ``},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, err := ParseRequest([]byte(c.line))

			if err != nil {
				t.Fatalf("ParseRequest error = %v, want nil", err)
			}
			if req.ID != c.id || req.Cmd != c.cmd || string(req.Args) != c.args {
				t.Errorf("request = %q %q %q, want %q %q %q", req.ID, req.Cmd, req.Args, c.id, c.cmd, c.args)
			}
		})
	}
}

func TestParseRequestRejectsBadLines(t *testing.T) {
	cases := []struct {
		name, line, code, id string
	}{
		{"not json", `hello`, CodeBadRequest, ""},
		{"empty object", `{}`, CodeBadRequest, ""},
		{"id missing", `{"v":1,"cmd":"player.stop"}`, CodeBadRequest, ""},
		{"id empty", `{"v":1,"id":"","cmd":"player.stop"}`, CodeBadRequest, ""},
		{"id is a number", `{"v":1,"id":7,"cmd":"player.stop"}`, CodeBadRequest, ""},
		{"v missing", `{"id":"1","cmd":"player.stop"}`, CodeBadRequest, "1"},
		{"v is a string", `{"v":"1","id":"1","cmd":"player.stop"}`, CodeBadRequest, ""},
		{"cmd missing", `{"v":1,"id":"1"}`, CodeBadRequest, "1"},
		{"cmd empty", `{"v":1,"id":"1","cmd":""}`, CodeBadRequest, "1"},
		{"other version", `{"v":2,"id":"1","cmd":"player.stop"}`, CodeUnsupportedVersion, "1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req, err := ParseRequest([]byte(c.line))

			if err == nil {
				t.Fatalf("ParseRequest error = nil, want %s", c.code)
			}
			if err.Code != c.code {
				t.Errorf("code = %s, want %s", err.Code, c.code)
			}
			if req.ID != c.id {
				t.Errorf("id = %q, want %q", req.ID, c.id)
			}
		})
	}
}

func TestUnsupportedVersionListsSupportedVersions(t *testing.T) {
	_, err := ParseRequest([]byte(`{"v":9,"id":"1","cmd":"x"}`))

	b, _ := FailReply("1", err)
	want := `{"v":1,"id":"1","ok":false,"error":{"code":"unsupported_version","message":"version 9 is not supported","data":{"supported":[1]}}}` + "\n"
	if string(b) != want {
		t.Errorf("reply = %s, want %s", b, want)
	}
}

func TestDecodeArgs(t *testing.T) {
	var a PlayArgs
	if err := DecodeArgs(json.RawMessage(`{"track":3}`), &a); err != nil || a.Track == nil || *a.Track != 3 {
		t.Errorf("DecodeArgs track = %v, %v, want 3", a.Track, err)
	}

	var none PlayArgs
	if err := DecodeArgs(nil, &none); err != nil || none.Track != nil {
		t.Errorf("DecodeArgs without args = %v, %v, want nil track", none.Track, err)
	}

	var bad PlayArgs
	err := DecodeArgs(json.RawMessage(`{"track":"three"}`), &bad)
	if err == nil || err.Code != CodeInvalidArgs {
		t.Errorf("DecodeArgs wrong type error = %v, want %s", err, CodeInvalidArgs)
	}
}

func TestOKReplyMatchesTheDocument(t *testing.T) {
	track, disc := 3, "d41d"
	state := StateData{
		Source: SourceCD, Status: "loading", Track: &track, PositionMS: 0, Volume: 80, VolumeMax: 100,
		Shuffle: false, Drive: "ready", DiscID: &disc,
	}

	b, err := OKReply("2", state)

	if err != nil {
		t.Fatalf("OKReply error = %v", err)
	}
	want := `{"v":1,"id":"2","ok":true,"result":{"status":"loading","track":3,"position_ms":0,"volume":80,"volume_max":100,"shuffle":false,"drive":"ready","disc_id":"d41d","error":null,"source":"cd","path":null,"song":null}}` + "\n"
	if string(b) != want {
		t.Errorf("reply = %s, want %s", b, want)
	}
}

func TestOKReplyWithoutResultSendsEmptyObject(t *testing.T) {
	b, _ := OKReply("1", nil)

	want := `{"v":1,"id":"1","ok":true,"result":{}}` + "\n"
	if string(b) != want {
		t.Errorf("reply = %s, want %s", b, want)
	}
}

func TestFailReplyWithoutIDSendsNull(t *testing.T) {
	b, _ := FailReply("", &Error{Code: CodeBadRequest, Message: "invalid JSON"})

	want := `{"v":1,"id":null,"ok":false,"error":{"code":"bad_request","message":"invalid JSON"}}` + "\n"
	if string(b) != want {
		t.Errorf("reply = %s, want %s", b, want)
	}
}

func TestEventLines(t *testing.T) {
	b, _ := EventLine("position", PositionData{Track: new(3), PositionMS: 1000})
	want := `{"v":1,"event":"position","data":{"track":3,"position_ms":1000,"path":null}}` + "\n"
	if string(b) != want {
		t.Errorf("position event = %s, want %s", b, want)
	}

	code := &ErrorData{Code: CodeDriveLost, Message: "drive lost"}
	b, _ = EventLine("state", StateData{Source: SourceCD, Status: "stopped", Volume: 80, VolumeMax: 100, Drive: "lost", Error: code})
	want = `{"v":1,"event":"state","data":{"status":"stopped","track":null,"position_ms":0,"volume":80,"volume_max":100,"shuffle":false,"drive":"lost","disc_id":null,"error":{"code":"drive_lost","message":"drive lost"},"source":"cd","path":null,"song":null}}` + "\n"
	if string(b) != want {
		t.Errorf("state event = %s, want %s", b, want)
	}
}

func TestEncodeRequestMatchesTheDocument(t *testing.T) {
	track := 3
	b, err := EncodeRequest("7", "player.play", PlayArgs{Track: &track})
	if err != nil {
		t.Fatalf("EncodeRequest error = %v", err)
	}
	if want := `{"v":1,"id":"7","cmd":"player.play","args":{"track":3}}` + "\n"; string(b) != want {
		t.Errorf("request = %s, want %s", b, want)
	}

	b, _ = EncodeRequest("3", "player.next", nil)
	if want := `{"v":1,"id":"3","cmd":"player.next"}` + "\n"; string(b) != want {
		t.Errorf("request = %s, want %s", b, want)
	}
}

func TestEncodedRequestsParseBack(t *testing.T) {
	b, _ := EncodeRequest("9", "player.volume", VolumeArgs{Level: new(int)})

	req, perr := ParseRequest(b)

	if perr != nil || req.ID != "9" || req.Cmd != "player.volume" || string(req.Args) != `{"level":0}` {
		t.Errorf("parsed = %+v, %v, want id 9 player.volume level 0", req, perr)
	}
}

func TestParseMessageReadsRepliesAndEvents(t *testing.T) {
	ok, err := ParseMessage([]byte(`{"v":1,"id":"2","ok":true,"result":{"a":1}}`))
	if err != nil || ok.IsEvent() || !ok.OK || ok.ID == nil || *ok.ID != "2" || string(ok.Result) != `{"a":1}` {
		t.Errorf("ok reply = %+v, %v", ok, err)
	}

	fail, err := ParseMessage([]byte(`{"v":1,"id":null,"ok":false,"error":{"code":"bad_request","message":"x"}}`))
	if err != nil || fail.OK || fail.ID != nil || fail.Error == nil || fail.Error.Code != CodeBadRequest {
		t.Errorf("failed reply = %+v, %v", fail, err)
	}

	ev, err := ParseMessage([]byte(`{"v":1,"event":"position","data":{"track":3,"position_ms":1000,"path":null}}`))
	if err != nil || !ev.IsEvent() || ev.Event != "position" || string(ev.Data) != `{"track":3,"position_ms":1000,"path":null}` {
		t.Errorf("event = %+v, %v", ev, err)
	}
}

func TestParseMessageRejectsNonMessages(t *testing.T) {
	for _, in := range []string{"", "nope", `{}`, `{"v":1}`} {
		if _, err := ParseMessage([]byte(in)); err == nil {
			t.Errorf("ParseMessage(%q) error = nil, want an error", in)
		}
	}
}

func TestEncodedLinesAreOneLine(t *testing.T) {
	b, _ := OKReply("1", map[string]string{"text": "a\nb"})

	if strings.Count(string(b), "\n") != 1 || !strings.HasSuffix(string(b), "\n") {
		t.Errorf("line = %q, want exactly one trailing newline", b)
	}
}

func TestLargestAllowedCoverFitsTheClientLineLimit(t *testing.T) {
	const maxCover, clientLine = 150 << 10, 256 << 10
	id := "1"

	line, err := OKReply(id, CoverData{Mime: "image/jpeg", Data: make([]byte, maxCover)})

	if err != nil {
		t.Fatalf("OKReply error = %v, want nil", err)
	}
	if len(line) >= clientLine {
		t.Errorf("cover reply = %d bytes, want under %d", len(line), clientLine)
	}
}
