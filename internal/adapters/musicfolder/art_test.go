package musicfolder

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

func TestSaveArtTakesFreeNamesOnly(t *testing.T) {
	root := t.TempDir()
	old := write(t, root, "A/cover.png", header)
	write(t, root, "A/booklet-04.jpg", header)
	f := New(root, nil, slog.Default())
	page := [][]byte{[]byte("x"), []byte("y")}

	if err := f.SaveArt("A", domain.ArtCover, page[:1]); err != nil {
		t.Fatalf("SaveArt cover = %v, want nil", err)
	}
	if err := f.SaveArt("A", domain.ArtBooklet, page); err != nil {
		t.Fatalf("SaveArt booklet = %v, want nil", err)
	}
	for _, name := range []string{"art-2.jpg", "booklet-05.jpg", "booklet-06.jpg"} {
		if _, err := os.Stat(filepath.Join(root, "A", name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if b, err := os.ReadFile(old); err != nil || string(b) == "x" {
		t.Errorf("cover.png changed, %v", err)
	}
	for _, folder := range []string{".", "..", "gone", "A/cover.png"} {
		if err := f.SaveArt(folder, domain.ArtCover, page[:1]); !errors.Is(err, domain.ErrNoSuchFile) {
			t.Errorf("SaveArt(%q) = %v, want no such file", folder, err)
		}
	}
}
