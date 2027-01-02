// Package mp3 reads the tags and the length of an MP3 file without decoding it.
package mp3

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	headerSize = 10
	v1Size     = 128
	// maxText skips big frames, for example a cover.
	maxText = 1 << 10
	// syncWindow is how far after the tag the first audio frame is looked for.
	syncWindow = 16 << 10
)

// frameNames maps the frame ids of ID3v2.2, 2.3 and 2.4 to one name.
var frameNames = map[string]string{
	"TT2": "title", "TIT2": "title",
	"TP1": "artist", "TPE1": "artist",
	"TAL": "album", "TALB": "album",
	"TYE": "date", "TYER": "date", "TDRC": "date",
	"TRK": "number", "TRCK": "number",
	"TCO": "genre", "TCON": "genre",
}

// Read returns the tags and the length the file has, as a song without a path.
// Missing or broken values are empty. Only a failed read is an error.
func Read(src io.ReadSeeker) (domain.Song, error) {
	var song domain.Song
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return song, err
	}
	start, err := readV2(src, &song)
	if err != nil {
		return domain.Song{}, err
	}
	end := size
	if size >= v1Size {
		tail, err := readAt(src, size-v1Size, v1Size)
		if err != nil {
			return domain.Song{}, err
		}
		if string(tail[:3]) == "TAG" {
			end -= v1Size
			readV1(tail, &song)
		}
	}
	window, err := readAt(src, start, syncWindow)
	if err != nil {
		return domain.Song{}, err
	}
	song.Length = length(window, end-start)
	return song, nil
}

// readAt returns up to n bytes from offset, fewer at the end of the file.
func readAt(src io.ReadSeeker, offset int64, n int) ([]byte, error) {
	if _, err := src.Seek(offset, io.SeekStart); err != nil {
		return nil, err
	}
	b := make([]byte, n)
	read, err := io.ReadFull(src, b)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return b[:read], err
}

// readV2 reads the text frames of the ID3v2 tag at the start of the file and
// returns where the audio begins.
func readV2(src io.ReadSeeker, song *domain.Song) (int64, error) {
	head, err := readAt(src, 0, headerSize)
	if err != nil || len(head) < headerSize || string(head[:3]) != "ID3" {
		return 0, err
	}
	version, flags := head[3], head[5]
	end := headerSize + syncSafe(head[6:10])
	audio := end
	if flags&0x10 != 0 {
		audio += headerSize
	}
	if version < 2 || version > 4 {
		return audio, nil
	}
	offset := int64(headerSize)
	if version > 2 && flags&0x40 != 0 {
		ext, err := readAt(src, offset, 4)
		if err != nil || len(ext) < 4 {
			return audio, err
		}
		if version == 4 {
			offset += syncSafe(ext)
		} else {
			offset += 4 + int64(binary.BigEndian.Uint32(ext))
		}
	}
	idSize, frameHead := 4, headerSize
	if version == 2 {
		idSize, frameHead = 3, 6
	}
	for offset+int64(frameHead) <= end {
		h, err := readAt(src, offset, frameHead)
		if err != nil || len(h) < frameHead || h[0] == 0 {
			return audio, err
		}
		var n int64
		switch version {
		case 2:
			n = int64(h[3])<<16 | int64(h[4])<<8 | int64(h[5])
		case 3:
			n = int64(binary.BigEndian.Uint32(h[4:8]))
		default:
			n = syncSafe(h[4:8])
		}
		offset += int64(frameHead)
		if n <= 0 || offset+n > end {
			return audio, nil
		}
		packed := version == 3 && h[9]&0xc0 != 0 || version == 4 && h[9]&0x0c != 0
		if name := frameNames[string(h[:idSize])]; name != "" && n <= maxText && !packed {
			body, err := readAt(src, offset, int(n))
			if err != nil {
				return audio, err
			}
			set(song, name, text(body))
		}
		offset += n
	}
	return audio, nil
}

// readV1 fills what is still empty from the 128 byte tag at the end of the file.
func readV1(tag []byte, song *domain.Song) {
	field := func(b []byte) string { return clean(latin1(b)) }
	set(song, "title", field(tag[3:33]))
	set(song, "artist", field(tag[33:63]))
	set(song, "album", field(tag[63:93]))
	set(song, "date", field(tag[93:97]))
	if tag[125] == 0 && tag[126] != 0 {
		set(song, "number", strconv.Itoa(int(tag[126])))
	}
}

// set stores a value. The first value of a name wins.
func set(song *domain.Song, name, value string) {
	if value == "" {
		return
	}
	switch name {
	case "title":
		if song.Title == "" {
			song.Title = value
		}
	case "artist":
		if song.Artist == "" {
			song.Artist = value
		}
	case "album":
		if song.Album == "" {
			song.Album = value
		}
	case "date":
		if song.Year == 0 && len(value) >= 4 {
			song.Year = leadingNumber(value[:4])
		}
	case "number":
		if song.Number == 0 {
			song.Number = leadingNumber(value)
		}
	case "genre":
		if strings.HasPrefix(value, "(") {
			_, value, _ = strings.Cut(value, ")")
		}
		if _, err := strconv.Atoi(value); err != nil && value != "" && len(song.Genres) == 0 {
			song.Genres = []string{value}
		}
	}
}

// leadingNumber returns the digits at the start of s as a number, or 0.
func leadingNumber(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0
	}
	return n
}

// text decodes the body of a text frame. The first byte names the encoding.
func text(body []byte) string {
	if len(body) < 2 {
		return ""
	}
	data := body[1:]
	switch body[0] {
	case 0:
		return clean(latin1(data))
	case 1, 2:
		order := binary.ByteOrder(binary.BigEndian)
		if bytes.HasPrefix(data, []byte{0xff, 0xfe}) {
			order = binary.LittleEndian
		}
		if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
			data = data[2:]
		}
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = order.Uint16(data[2*i:])
		}
		return clean(string(utf16.Decode(units)))
	case 3:
		return clean(string(data))
	}
	return ""
}

func latin1(b []byte) string {
	runes := make([]rune, len(b))
	for i, c := range b {
		runes[i] = rune(c)
	}
	return string(runes)
}

// clean keeps the text up to the first zero, as valid UTF-8 without outer spaces.
func clean(s string) string {
	s, _, _ = strings.Cut(s, "\x00")
	return strings.TrimSpace(strings.ToValidUTF8(s, "\uFFFD"))
}

// syncSafe reads four bytes of seven bits each.
func syncSafe(b []byte) int64 {
	return int64(b[0]&0x7f)<<21 | int64(b[1]&0x7f)<<14 | int64(b[2]&0x7f)<<7 | int64(b[3]&0x7f)
}

// frame is the header of one MPEG audio layer III frame.
type frame struct {
	rate, bitrate, samples int
	// info is where a Xing header would start.
	info int
	// size is the length of the frame in bytes.
	size int
}

// parseFrame reads a layer III frame header.
func parseFrame(b []byte) (frame, bool) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 || b[1]&0x06 != 0x02 {
		return frame{}, false
	}
	version, bitrateIndex, rateIndex := b[1]>>3&3, b[2]>>4, b[2]>>2&3
	if version == 1 || bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 {
		return frame{}, false
	}
	mono := b[3]>>6 == 3
	rates := [3]int{44100, 48000, 32000}
	bitrates := [15]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	f := frame{rate: rates[rateIndex], bitrate: bitrates[bitrateIndex] * 1000, samples: 1152, info: 4 + 32}
	if mono {
		f.info = 4 + 17
	}
	if version != 3 {
		bitrates = [15]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
		f.rate /= 2
		if version == 0 {
			f.rate /= 2
		}
		f.bitrate, f.samples, f.info = bitrates[bitrateIndex]*1000, 576, 4+17
		if mono {
			f.info = 4 + 9
		}
	}
	f.size = f.samples/8*f.bitrate/f.rate + int(b[2]>>1&1)
	return f, true
}

// length finds the first audio frame in window. A Xing or VBRI header gives the
// frame count, else the bit rate is taken as constant over size bytes.
func length(window []byte, size int64) time.Duration {
	for i := 0; i+4 <= len(window); i++ {
		f, ok := parseFrame(window[i:])
		if !ok {
			continue
		}
		if next := i + f.size; next+4 <= len(window) {
			if _, ok := parseFrame(window[next:]); !ok {
				continue
			}
		}
		if n := frameCount(window[i:], f.info); n > 0 {
			return time.Duration(int64(n) * int64(f.samples) * int64(time.Second) / int64(f.rate))
		}
		left := max(size-int64(i), 0)
		return time.Duration(left*8*1000/int64(f.bitrate)) * time.Millisecond
	}
	return 0
}

// frameCount returns the frame count of a Xing, Info or VBRI header, or 0.
func frameCount(b []byte, info int) uint32 {
	if len(b) >= info+12 {
		if tag := string(b[info : info+4]); (tag == "Xing" || tag == "Info") && b[info+7]&1 != 0 {
			return binary.BigEndian.Uint32(b[info+8:])
		}
	}
	const vbri = 4 + 32
	if len(b) >= vbri+18 && string(b[vbri:vbri+4]) == "VBRI" {
		return binary.BigEndian.Uint32(b[vbri+14:])
	}
	return 0
}
