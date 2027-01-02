package domain

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrLyricsBusy means the lyrics service refused the request for now.
var ErrLyricsBusy = errors.New("the lyrics service is busy, try again in a moment")

// LyricLine is one line of lyrics and the position at which it starts.
type LyricLine struct {
	At   time.Duration
	Text string
}

// MaxLyricShift is how far the lines of a song may be moved, either way.
const MaxLyricShift = 10 * time.Second

// ErrInvalidShift means the shift is outside its limit.
var ErrInvalidShift = errors.New("the lyrics shift must be -10000 to 10000 ms")

// offsetTag is the LRC tag that moves all lines. A positive value shows them earlier.
var offsetTag = regexp.MustCompile(`(?im)^\x{FEFF}?\[offset:\s*([+-]?\d{1,6})\s*\]\r?\n?`)

// LyricShift is how much later than written the lines of an LRC text show.
func LyricShift(text string) time.Duration {
	m := offsetTag.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	ms, _ := strconv.Atoi(m[1])
	return -time.Duration(ms) * time.Millisecond
}

// ShiftLRC returns the LRC text with its lines moved to show shift later than written.
func ShiftLRC(text string, shift time.Duration) string {
	text = offsetTag.ReplaceAllString(text, "")
	if shift == 0 {
		return text
	}
	return "[offset:" + strconv.FormatInt(-shift.Milliseconds(), 10) + "]\n" + text
}

var lyricTime = regexp.MustCompile(`^\[(\d{1,3}):([0-5]\d)(?:[.:](\d{1,3}))?\]`)

// ParseLRC returns the timed lines of an LRC text in time order, moved by its
// offset tag. Lines without a time are left out.
func ParseLRC(text string) []LyricLine {
	var lines []LyricLine
	shift := LyricShift(text)
	for row := range strings.Lines(text) {
		row = strings.TrimSpace(strings.TrimPrefix(row, "\ufeff"))
		var times []time.Duration
		for m := lyricTime.FindStringSubmatch(row); m != nil; m = lyricTime.FindStringSubmatch(row) {
			minutes, _ := strconv.Atoi(m[1])
			seconds, _ := strconv.Atoi(m[2])
			millis, _ := strconv.Atoi((m[3] + "000")[:3])
			times = append(times, time.Duration(minutes)*time.Minute+time.Duration(seconds)*time.Second+time.Duration(millis)*time.Millisecond)
			row = row[len(m[0]):]
		}
		for _, at := range times {
			lines = append(lines, LyricLine{At: max(0, at+shift), Text: strings.TrimSpace(row)})
		}
	}
	slices.SortStableFunc(lines, func(a, b LyricLine) int { return cmp.Compare(a.At, b.At) })
	return lines
}
