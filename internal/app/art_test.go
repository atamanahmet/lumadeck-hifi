package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"sync/atomic"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type fakeArt struct {
	images  map[string][]domain.ArtImage
	picture []byte
	saved   [][]byte
	asked   atomic.Int32
}

func (f *fakeArt) Releases(context.Context, string) ([]domain.ArtRelease, error) {
	f.asked.Add(1)
	return []domain.ArtRelease{{ID: "front"}, {ID: "down"}, {ID: "booklet"}}, nil
}

func (f *fakeArt) Images(_ context.Context, release string) ([]domain.ArtImage, error) {
	f.asked.Add(1)
	if release == "down" {
		return nil, errors.New("timeout")
	}
	return f.images[release], nil
}

func (f *fakeArt) Picture(context.Context, string, string, int, int64) ([]byte, error) {
	return f.picture, nil
}

func (f *fakeArt) HasFolder(folder string) bool { return folder == "A" }

func (f *fakeArt) SaveArt(_ string, _ domain.ArtKind, pictures [][]byte) error {
	f.saved = pictures
	return nil
}

func TestArtSearchKeepsOnlyReleasesWithTheKind(t *testing.T) {
	f := &fakeArt{images: map[string][]domain.ArtImage{"front": {{ID: "1", Cover: true}}, "booklet": {{ID: "2", Booklet: true}}}}

	got, err := NewArt(f, f).Search(context.Background(), "q", domain.ArtBooklet)

	if err != nil || len(got) != 1 || got[0].ID != "booklet" || got[0].Images[0] != "2" {
		t.Errorf("Search = %+v, %v, want the booklet release only", got, err)
	}
}

func TestArtSearchKeepsTheOrderAndAsksOnlyForWhatFailedBefore(t *testing.T) {
	f := &fakeArt{images: map[string][]domain.ArtImage{"front": {{ID: "1", Cover: true}}, "booklet": {{ID: "2", Cover: true}}}}
	art := NewArt(f, f)

	for range 2 {
		got, err := art.Search(context.Background(), "Q", domain.ArtCover)
		if err != nil || len(got) != 2 || got[0].ID != "front" || got[1].ID != "booklet" {
			t.Fatalf("Search = %+v, %v, want front then booklet", got, err)
		}
	}

	if n := f.asked.Load(); n != 5 {
		t.Errorf("requests = %d, want 4 for the first search and 1 for the failed release", n)
	}
}

func TestArtDownloadCutsOnlyAWideBookletPage(t *testing.T) {
	wide := func(width, height int) []byte {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, height)), nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for _, c := range []struct {
		width, height, pages int
		kind                 domain.ArtKind
	}{{360, 200, 2, domain.ArtBooklet}, {358, 200, 1, domain.ArtBooklet}, {360, 200, 1, domain.ArtCover}} {
		f := &fakeArt{picture: wide(c.width, c.height)}
		if err := NewArt(f, f).Download(context.Background(), "A", c.kind, "r", "1"); err != nil || len(f.saved) != c.pages {
			t.Fatalf("Download %dx%d kind %v = %d pages, %v, want %d", c.width, c.height, c.kind, len(f.saved), err, c.pages)
		}
		if c.pages == 2 {
			if page, err := jpeg.DecodeConfig(bytes.NewReader(f.saved[0])); err != nil || page.Width != c.width/2 {
				t.Errorf("first page width = %d, %v, want %d", page.Width, err, c.width/2)
			}
		}
	}
}
