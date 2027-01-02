package filestate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadGivesTheDefaultWhenTheFileIsMissing(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "state.json"))

	if got, _ := s.Load(); got != DefaultVolume {
		t.Errorf("Load() = %d, want %d", got, DefaultVolume)
	}
}

func TestSaveThenLoadKeepsTheVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "state.json")

	if err := New(path).Save(35, 100); err != nil {
		t.Fatalf("Save error = %v, want nil", err)
	}

	if got, _ := New(path).Load(); got != 35 {
		t.Errorf("Load() = %d, want 35", got)
	}
}

func TestSaveReplacesAnOlderValueAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s := New(path)

	s.Save(10, 100)
	s.Save(20, 100)

	if got, _ := s.Load(); got != 20 {
		t.Errorf("Load() = %d, want 20", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("files in the folder = %d, want 1", len(entries))
	}
}

func TestLoadGivesTheDefaultForBrokenOrOutOfRangeContent(t *testing.T) {
	for _, content := range []string{"not json", `{"volume":-5}`, `{"volume":101}`, ``} {
		path := filepath.Join(t.TempDir(), "state.json")
		os.WriteFile(path, []byte(content), 0o644)

		if got, _ := New(path).Load(); got != DefaultVolume {
			t.Errorf("Load() for %q = %d, want %d", content, got, DefaultVolume)
		}
	}
}

func TestZeroVolumeIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	New(path).Save(0, 100)

	if got, _ := New(path).Load(); got != 0 {
		t.Errorf("Load() = %d, want 0", got)
	}
}

func TestTheSavedVolumeNeverComesBackAboveTheHighest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(path, []byte(`{"volume":90,"volume_max":40}`), 0o644)

	if level, highest := New(path).Load(); level != 40 || highest != 40 {
		t.Errorf("Load() = %d, %d, want 40, 40", level, highest)
	}
}
