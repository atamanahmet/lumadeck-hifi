package domain

import (
	"slices"
	"testing"
	"time"
)

func TestParseLRCOrdersTimedLinesAndSkipsTheRest(t *testing.T) {
	text := "\ufeff[ar:Someone]\r\n[00:12.50] second\r\n[00:01.2][01:00.005]twice\r\nno time\r\n[00:20]\r\n"

	got := ParseLRC(text)

	want := []LyricLine{
		{1200 * time.Millisecond, "twice"},
		{12500 * time.Millisecond, "second"},
		{20 * time.Second, ""},
		{time.Minute + 5*time.Millisecond, "twice"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ParseLRC = %v, want %v", got, want)
	}
}

func TestParseLRCOrdersLinesFarApart(t *testing.T) {
	got := ParseLRC("[01:04.87] c\n[00:43.19] a\n[00:55.22] b\n")

	var texts []string
	for _, line := range got {
		texts = append(texts, line.Text)
	}
	if want := []string{"a", "b", "c"}; !slices.Equal(texts, want) {
		t.Errorf("ParseLRC order = %v, want %v", texts, want)
	}
}

func TestAShiftedLRCMovesItsLinesAndCanBeUndone(t *testing.T) {
	text := "[00:01.00]a\n[00:05.00]b\n"

	shifted := ShiftLRC(ShiftLRC(text, time.Second), -2*time.Second)

	lines := ParseLRC(shifted)
	if LyricShift(shifted) != -2*time.Second || len(lines) != 2 || lines[0].At != 0 || lines[1].At != 3*time.Second {
		t.Errorf("shifted %q gives %v, want 0 and 3 s", shifted, lines)
	}
	if got := ShiftLRC(shifted, 0); got != text {
		t.Errorf("ShiftLRC back = %q, want %q", got, text)
	}
}
