package musicfolder

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"
)

func TestScanAddedIgnoresAnOldFileTime(t *testing.T) {
	root := t.TempDir()
	full := write(t, root, "a.flac", header)
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(full, old, old); err != nil {
		t.Fatal(err)
	}
	songs, err := New(root, nil, slog.Default()).Scan(context.Background())
	if err != nil || len(songs) != 1 || time.Since(songs[0].Added).Abs() > time.Minute {
		t.Errorf("Scan = %+v, %v, want a.flac added now", songs, err)
	}
}
