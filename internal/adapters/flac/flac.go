// Package flac reads the tags and the length from the header of a FLAC file.
package flac

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	blockStreamInfo    = 0
	blockVorbisComment = 4
	streamInfoSize     = 34
	// maxComment skips oversized comments, for example a cover stored as text.
	maxComment = 1 << 10
	maxGenres  = 8
)

// ErrFormat means the data is not a FLAC file or its header is broken.
var ErrFormat = errors.New("not a valid flac file")

// Info is what the header of a FLAC file says. Missing values are empty.
type Info struct {
	Length      time.Duration
	Title       string
	Artist      string
	Album       string
	Date        string
	TrackNumber string
	Genres      []string
}

type reader struct {
	src io.ReadSeeker
	buf *bufio.Reader
}

// Read reads the header blocks and stops before the audio. Pictures are skipped
// without being read.
func Read(src io.ReadSeeker) (Info, error) {
	r := reader{src: src, buf: bufio.NewReader(src)}
	var info Info
	if err := r.marker(); err != nil {
		return Info{}, err
	}
	for first, last := true, false; !last; first = false {
		var head [4]byte
		if err := r.full(head[:]); err != nil {
			return Info{}, err
		}
		last = head[0]&0x80 != 0
		kind := head[0] & 0x7f
		size := int64(head[1])<<16 | int64(head[2])<<8 | int64(head[3])
		var err error
		switch {
		case first && (kind != blockStreamInfo || size != streamInfoSize):
			err = fmt.Errorf("no stream info: %w", ErrFormat)
		case kind == blockStreamInfo:
			info.Length, err = r.length()
		case kind == blockVorbisComment:
			return info, r.comments(size, &info)
		default:
			err = r.skip(size)
		}
		if err != nil {
			return Info{}, err
		}
	}
	return info, nil
}

// marker reads the file marker, after an ID3v2 tag when there is one.
func (r *reader) marker() error {
	var head [4]byte
	if err := r.full(head[:]); err != nil {
		return err
	}
	if string(head[:3]) == "ID3" {
		var rest [6]byte
		if err := r.full(rest[:]); err != nil {
			return err
		}
		size := int64(rest[2]&0x7f)<<21 | int64(rest[3]&0x7f)<<14 | int64(rest[4]&0x7f)<<7 | int64(rest[5]&0x7f)
		if rest[1]&0x10 != 0 {
			size += 10
		}
		if err := r.skip(size); err != nil {
			return err
		}
		if err := r.full(head[:]); err != nil {
			return err
		}
	}
	if string(head[:]) != "fLaC" {
		return ErrFormat
	}
	return nil
}

func (r *reader) length() (time.Duration, error) {
	var b [streamInfoSize]byte
	if err := r.full(b[:]); err != nil {
		return 0, err
	}
	v := binary.BigEndian.Uint64(b[10:18])
	rate, total := v>>44, v&(1<<36-1)
	if rate == 0 {
		return 0, nil
	}
	return time.Duration(total/rate)*time.Second + time.Duration(total%rate)*time.Second/time.Duration(rate), nil
}

// comments reads the Vorbis comment block of the given size into info.
func (r *reader) comments(size int64, info *Info) error {
	left := size
	next := func() (int64, error) {
		var b [4]byte
		if left < 4 {
			return 0, fmt.Errorf("short comment block: %w", ErrFormat)
		}
		if err := r.full(b[:]); err != nil {
			return 0, err
		}
		left -= 4
		return int64(binary.LittleEndian.Uint32(b[:])), nil
	}
	take := func(n int64) error {
		if n > left {
			return fmt.Errorf("comment past its block: %w", ErrFormat)
		}
		left -= n
		return nil
	}
	vendor, err := next()
	if err != nil {
		return err
	}
	if err := take(vendor); err != nil {
		return err
	}
	if err := r.skip(vendor); err != nil {
		return err
	}
	count, err := next()
	if err != nil {
		return err
	}
	for range count {
		n, err := next()
		if err != nil {
			return err
		}
		if err := take(n); err != nil {
			return err
		}
		if n > maxComment {
			if err := r.skip(n); err != nil {
				return err
			}
			continue
		}
		b := make([]byte, n)
		if err := r.full(b); err != nil {
			return err
		}
		info.set(string(b))
	}
	return nil
}

// set stores one NAME=value comment. The first value of a name wins, genres are all kept.
func (i *Info) set(comment string) {
	name, value, ok := strings.Cut(comment, "=")
	value = strings.TrimSpace(strings.ToValidUTF8(value, "\uFFFD"))
	if !ok || value == "" {
		return
	}
	var dst *string
	switch strings.ToUpper(name) {
	case "TITLE":
		dst = &i.Title
	case "ARTIST":
		dst = &i.Artist
	case "ALBUM":
		dst = &i.Album
	case "DATE":
		dst = &i.Date
	case "TRACKNUMBER":
		dst = &i.TrackNumber
	case "GENRE":
		if len(i.Genres) < maxGenres {
			i.Genres = append(i.Genres, value)
		}
		return
	default:
		return
	}
	if *dst == "" {
		*dst = value
	}
}

func (r *reader) full(b []byte) error {
	_, err := io.ReadFull(r.buf, b)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("file ends inside the header: %w", ErrFormat)
	}
	return err
}

// skip moves past n bytes, by seeking when they are not buffered yet.
func (r *reader) skip(n int64) error {
	if n <= int64(r.buf.Buffered()) {
		_, err := r.buf.Discard(int(n))
		return err
	}
	if _, err := r.src.Seek(n-int64(r.buf.Buffered()), io.SeekCurrent); err != nil {
		return err
	}
	r.buf.Reset(r.src)
	return nil
}
