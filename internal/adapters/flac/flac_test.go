package flac

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// file builds a FLAC header with one second of audio and the given comments.
func file(comments ...string) []byte {
	b := []byte("fLaC\x00\x00\x00\x22")
	info := make([]byte, streamInfoSize)
	binary.BigEndian.PutUint64(info[10:], 48000<<44|48000)
	b = append(b, info...)
	body := binary.LittleEndian.AppendUint32(nil, 0)
	body = binary.LittleEndian.AppendUint32(body, uint32(len(comments)))
	for _, c := range comments {
		body = binary.LittleEndian.AppendUint32(body, uint32(len(c)))
		body = append(body, c...)
	}
	b = append(b, 0x80|blockVorbisComment, byte(len(body)>>16), byte(len(body)>>8), byte(len(body)))
	return append(b, body...)
}

func TestReadFileFromAnEncoder(t *testing.T) {
	f, err := os.Open("testdata/tagged.flac")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	got, err := Read(f)

	want := Info{
		Length: 1500 * time.Millisecond, Title: "Test Song", Artist: "Test Artist",
		Album: "Test Album", Date: "2001-02-03", TrackNumber: "1/8", Genres: []string{"Test Genre"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Read = %+v, %v, want %+v", got, err, want)
	}
}

func TestReadKeepsEveryGenreAndSkipsOversizedComments(t *testing.T) {
	data := file("METADATA_BLOCK_PICTURE="+strings.Repeat("A", 100_000), "genre=Rock", "GENRE=Metal", "Title=One", "title=Two")

	got, err := Read(bytes.NewReader(data))

	if err != nil || got.Title != "One" || !reflect.DeepEqual(got.Genres, []string{"Rock", "Metal"}) || got.Length != time.Second {
		t.Errorf("Read = %+v, %v", got, err)
	}
}

func TestReadSkipsAnID3TagBeforeTheMarker(t *testing.T) {
	data := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x05hello"), file("TITLE=x")...)

	got, err := Read(bytes.NewReader(data))

	if err != nil || got.Title != "x" {
		t.Errorf("Read = %+v, %v, want title x", got, err)
	}
}

func TestReadRejectsBrokenHeaders(t *testing.T) {
	whole := file("TITLE=x")
	lying := file("TITLE=x")
	binary.LittleEndian.PutUint32(lying[len(lying)-11:], 1<<31)
	cases := map[string][]byte{
		"empty":                  {},
		"another format":         []byte("RIFF....WAVE"),
		"cut in stream info":     whole[:20],
		"cut in a comment":       whole[:len(whole)-2],
		"comment past its block": lying,
	}
	for name, data := range cases {
		if _, err := Read(bytes.NewReader(data)); !errors.Is(err, ErrFormat) {
			t.Errorf("Read(%s) error = %v, want ErrFormat", name, err)
		}
	}
}
