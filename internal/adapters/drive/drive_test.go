package drive

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const sampleTOC = `cdparanoia III release 10.2 (September 11, 2008)

Table of contents (audio tracks only):
track        length               begin        copy pre ch
===========================================================
  1.    17216 [03:49.41]        0 [00:00.00]    no   no  2
  2.    21460 [04:46.10]    17216 [03:49.41]    no   no  2
  3.    12640 [02:48.40]    38676 [08:35.51]    no   no  2
TOTAL   51316 [11:24.16]    (audio only)
`

type fakeRun struct {
	calls  [][]string
	stdout string
	stderr string
	err    error
}

func (f *fakeRun) run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	return []byte(f.stdout), []byte(f.stderr), f.err
}

func newDrive(f *fakeRun) *Drive {
	d := New("/dev/disk/by-id/usb-TEST-0:0", f.run)
	d.stat = func(string) error { return nil }
	return d
}

func TestParseTOCReadsTracksAndLengths(t *testing.T) {
	tracks, id, err := ParseTOC(sampleTOC)

	if err != nil {
		t.Fatalf("ParseTOC error = %v, want nil", err)
	}
	if len(tracks) != 3 {
		t.Fatalf("tracks = %d, want 3", len(tracks))
	}
	want := time.Duration(17216) * time.Second / 75
	if tracks[0].Number != 1 || tracks[0].Length != want {
		t.Errorf("track 1 = %+v, want number 1 length %v", tracks[0], want)
	}
	if tracks[2].Start != 38676 || tracks[2].Sectors != 12640 {
		t.Errorf("track 3 start, sectors = %d, %d, want 38676, 12640", tracks[2].Start, tracks[2].Sectors)
	}
	if id == "" {
		t.Error("disc id is empty")
	}
}

func TestParseTOCGivesTheSameIDOnlyForTheSameTable(t *testing.T) {
	_, a, _ := ParseTOC(sampleTOC)
	_, b, _ := ParseTOC(sampleTOC)
	_, c, _ := ParseTOC(sampleTOC + "  4.    5000 [01:06.50]    51316 [11:24.16]    no   no  2\n")

	if a != b {
		t.Errorf("same table gave ids %s and %s", a, b)
	}
	if a == c {
		t.Errorf("different tables gave the same id %s", a)
	}
}

func TestParseTOCNumbersFromOneWhenADataTrackComesFirst(t *testing.T) {
	mixed := "  2.    21460 [04:46.10]    17216 [03:49.41]    no   no  2\n" +
		"  3.    12640 [02:48.40]    38676 [08:35.51]    no   no  2\n"

	tracks, _, err := ParseTOC(mixed)

	if err != nil || len(tracks) != 2 {
		t.Fatalf("ParseTOC = %d tracks, %v, want 2 tracks", len(tracks), err)
	}
	if tracks[0].Number != 1 || tracks[1].Number != 2 || tracks[0].Start != 17216 {
		t.Errorf("tracks = %+v, want numbers 1 and 2, first start 17216", tracks)
	}
}

func TestParseTOCRejectsAGapInTheTable(t *testing.T) {
	gap := "  1.    17216 [03:49.41]        0 [00:00.00]    no   no  2\n" +
		"  3.    12640 [02:48.40]    38676 [08:35.51]    no   no  2\n"

	if _, _, err := ParseTOC(gap); err == nil {
		t.Error("ParseTOC error = nil, want an error")
	}
}

func TestParseTOCRejectsTextWithoutATable(t *testing.T) {
	for _, in := range []string{"", "Unable to open disc.\n", "cdparanoia III release 10.2\n"} {
		if _, _, err := ParseTOC(in); err == nil {
			t.Errorf("ParseTOC(%q) error = nil, want an error", in)
		}
	}
}

func TestDiscReadsTheTableFromStderrWithTheConfiguredPath(t *testing.T) {
	f := &fakeRun{stderr: sampleTOC}
	d := newDrive(f)

	disc, err := d.Disc(context.Background())

	if err != nil {
		t.Fatalf("Disc error = %v, want nil", err)
	}
	if len(disc.Tracks) != 3 || disc.ID == "" {
		t.Errorf("disc = %+v, want 3 tracks and an id", disc)
	}
	want := []string{"cdparanoia", "-Q", "-d", "/dev/disk/by-id/usb-TEST-0:0"}
	if !slices.Equal(f.calls[0], want) {
		t.Errorf("command = %v, want %v", f.calls[0], want)
	}
}

func TestDiscReportsALostDriveWhenThePathIsGone(t *testing.T) {
	f := &fakeRun{stderr: sampleTOC}
	d := newDrive(f)
	d.stat = func(string) error { return os.ErrNotExist }

	_, err := d.Disc(context.Background())

	if !errors.Is(err, domain.ErrDriveLost) {
		t.Errorf("Disc error = %v, want drive lost", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("commands run = %v, want none", f.calls)
	}
}

func TestDiscClassifiesFailures(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		err    error
		want   error
	}{
		{"no medium", "Unable to read table of contents lead-in: No medium found\n", errors.New("exit 1"), domain.ErrNoDisc},
		{"drive gone", "Unable to open cdrom drive: No such file or directory\n", errors.New("exit 1"), domain.ErrDriveLost},
		{"timeout", "", context.DeadlineExceeded, domain.ErrDriveNotAnswering},
		{"unknown failure", "something odd\n", errors.New("exit 2"), domain.ErrDriveNotAnswering},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDrive(&fakeRun{stderr: c.stderr, err: c.err})

			_, err := d.Disc(context.Background())

			if !errors.Is(err, c.want) {
				t.Errorf("Disc error = %v, want %v", err, c.want)
			}
		})
	}
}

func TestDiscReportsNotAnsweringWhenTheContextExpired(t *testing.T) {
	d := newDrive(&fakeRun{err: errors.New("signal: killed")})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := d.Disc(ctx)

	if !errors.Is(err, domain.ErrDriveNotAnswering) {
		t.Errorf("Disc error = %v, want drive not answering", err)
	}
}

func TestEjectRunsEjectWithTheConfiguredPath(t *testing.T) {
	f := &fakeRun{}
	d := newDrive(f)

	err := d.Eject(context.Background())

	if err != nil {
		t.Fatalf("Eject error = %v, want nil", err)
	}
	want := []string{"eject", "/dev/disk/by-id/usb-TEST-0:0"}
	if !slices.Equal(f.calls[0], want) {
		t.Errorf("command = %v, want %v", f.calls[0], want)
	}
}

func TestEjectFailureAndLostPath(t *testing.T) {
	d := newDrive(&fakeRun{err: errors.New("exit 1"), stderr: "busy"})
	if err := d.Eject(context.Background()); !errors.Is(err, domain.ErrDriveNotAnswering) {
		t.Errorf("Eject error = %v, want drive not answering", err)
	}

	d.stat = func(string) error { return os.ErrNotExist }
	if err := d.Eject(context.Background()); !errors.Is(err, domain.ErrDriveLost) {
		t.Errorf("Eject error = %v, want drive lost", err)
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("LUMADECK_HELPER") == "sleep" {
		time.Sleep(time.Minute)
	}
}

func TestRealRunnerStopsAtTheDeadline(t *testing.T) {
	t.Setenv("LUMADECK_HELPER", "sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, _, err := execRunner(ctx, os.Args[0], "-test.run=^TestHelperProcess$")

	if err == nil {
		t.Error("runner error = nil, want an error after the deadline")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("runner took %v, want it to stop near the 200ms deadline", took)
	}
}

func TestPathIsTheConfiguredOne(t *testing.T) {
	if got := New("/dev/disk/by-id/x", nil).Path(); got != "/dev/disk/by-id/x" {
		t.Errorf("Path() = %q, want the configured path", got)
	}
}
