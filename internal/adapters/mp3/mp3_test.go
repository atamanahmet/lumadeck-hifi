package mp3

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
	"unicode/utf16"
)

// audio is n frames of MPEG1 layer III, 128 kbit, 44100 Hz stereo.
func audio(n int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x00})
	return bytes.Repeat(frame, n)
}

func textFrame(id string, encoding byte, value []byte) []byte {
	b := append([]byte(id), 0, 0, 0, 0, 0, 0, encoding)
	binary.BigEndian.PutUint32(b[4:8], uint32(len(value)+1))
	return append(b, value...)
}

func tag(frames ...[]byte) []byte {
	body := bytes.Join(frames, nil)
	n := len(body)
	head := []byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(head, body...)
}

func utf16le(s string) []byte {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

func TestReadTakesTagsInBothEncodingsAndSkipsACover(t *testing.T) {
	file := append(tag(
		textFrame("APIC", 0, make([]byte, 5000)),
		textFrame("TIT2", 1, utf16le("Gülü Sevdim")),
		textFrame("TPE1", 3, []byte("Ferdi Özbeğen")),
		textFrame("TALB", 0, []byte("Piyanist")),
		textFrame("TRCK", 0, []byte("2/13")),
		textFrame("TYER", 0, []byte("1984")),
		textFrame("TCON", 0, []byte("(17)Rock")),
	), audio(3)...)

	got, err := Read(bytes.NewReader(file))

	if err != nil || got.Title != "Gülü Sevdim" || got.Artist != "Ferdi Özbeğen" || got.Album != "Piyanist" ||
		got.Number != 2 || got.Year != 1984 || len(got.Genres) != 1 || got.Genres[0] != "Rock" {
		t.Errorf("Read = %+v, %v", got, err)
	}
}

func TestReadFallsBackToTheOldTagAtTheEnd(t *testing.T) {
	old := make([]byte, v1Size)
	copy(old, "TAG")
	copy(old[3:], "Song")
	copy(old[33:], "Band")
	old[126] = 7

	got, err := Read(bytes.NewReader(append(audio(3), old...)))

	if err != nil || got.Title != "Song" || got.Artist != "Band" || got.Number != 7 {
		t.Errorf("Read = %+v, %v", got, err)
	}
}

func TestLengthComesFromTheBitRateOrTheFrameCount(t *testing.T) {
	variable := audio(3)
	copy(variable[36:], "Xing")
	binary.BigEndian.PutUint32(variable[40:], 1)
	binary.BigEndian.PutUint32(variable[44:], 10000)
	for name, c := range map[string]struct {
		file []byte
		want time.Duration
	}{
		"constant": {audio(1000), 26 * time.Second},
		"variable": {variable, 261 * time.Second},
		"no audio": {[]byte("not an mp3 at all"), 0},
		"empty":    {nil, 0},
	} {
		got, err := Read(bytes.NewReader(c.file))
		if err != nil || got.Length.Truncate(time.Second) != c.want {
			t.Errorf("%s: length = %v, %v, want %v", name, got.Length, err, c.want)
		}
	}
}
