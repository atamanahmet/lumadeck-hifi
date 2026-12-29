package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

type fixedLibrary []domain.Song

func (l fixedLibrary) Songs() ([]domain.Song, int64) { return l, 7 }
func (l fixedLibrary) Has([]string) bool             { return true }
func (l fixedLibrary) Delete([]string) error         { return nil }

func TestLibrarySongsPagesStayUnderTheLineLimit(t *testing.T) {
	var lib fixedLibrary
	for i := range 3000 {
		lib = append(lib, domain.Song{Path: fmt.Sprintf("%04d.flac", i), Title: strings.Repeat("x", 100)})
	}
	s := New(nil, Options{Library: lib}, nil)
	var got []string
	pages := 0
	for len(got) < len(lib) {
		line, _ := s.dispatch(fmt.Appendf(nil, `{"v":1,"id":"1","cmd":"library.songs","args":{"offset":%d}}`, len(got)), nil)
		if len(line) > 256<<10 {
			t.Fatalf("reply is %d bytes, over the line limit", len(line))
		}
		m, err := protocol.ParseMessage(line)
		if err != nil || !m.OK {
			t.Fatalf("reply = %.200s", line)
		}
		var page struct {
			Songs    []protocol.SongData
			Total    int
			Revision int64
		}
		if err := json.Unmarshal(m.Result, &page); err != nil || page.Total != 3000 || page.Revision != 7 || len(page.Songs) == 0 {
			t.Fatalf("page = total %d, revision %d, %d songs, %v", page.Total, page.Revision, len(page.Songs), err)
		}
		for _, song := range page.Songs {
			got = append(got, song.Path)
		}
		pages++
	}
	if pages < 2 || got[0] != "0000.flac" || got[2999] != "2999.flac" {
		t.Errorf("got %d songs in %d pages", len(got), pages)
	}
}

func TestLibrarySongsSendsNullForMissingValuesAndRefusesABadOffset(t *testing.T) {
	s := New(nil, Options{Library: fixedLibrary{{Path: "a.flac", Title: "a"}}}, nil)

	line, _ := s.dispatch([]byte(`{"v":1,"id":"1","cmd":"library.songs"}`), nil)
	want := `{"path":"a.flac","title":"a","artist":null,"album":null,"genres":[],"year":null,"number":null,"length_ms":null,`
	if !strings.Contains(string(line), want) {
		t.Errorf("reply = %s, want it to contain %s", line, want)
	}

	line, _ = s.dispatch([]byte(`{"v":1,"id":"2","cmd":"library.songs","args":{"offset":-1}}`), nil)
	if !strings.Contains(string(line), protocol.CodeInvalidArgs) {
		t.Errorf("reply = %s, want invalid_args", line)
	}

	line, _ = s.dispatch([]byte(`{"v":1,"id":"3","cmd":"library.songs","args":{"offset":9}}`), nil)
	if !strings.Contains(string(line), `"songs":[],"total":1`) {
		t.Errorf("reply = %s, want an empty page", line)
	}
}
