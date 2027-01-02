package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	// artBudget keeps every reply within the 30 seconds a gateway waits.
	artBudget      = 25 * time.Second
	artRequest     = 20 * time.Second
	maxArtReleases = 8
	maxArtImages   = 60
	// artParallel is how many releases the archive is asked about at once.
	artParallel    = 4
	keptSearches   = 20
	keptImageLists = 200
	previewSize    = 250
	maxPreview     = 150 << 10
	pictureSize    = 1200
	maxPicture     = 4 << 20
	maxPixels      = 4000 * 4000
)

// ArtSource finds pictures of releases on the network.
type ArtSource interface {
	Releases(ctx context.Context, query string) ([]domain.ArtRelease, error)
	Images(ctx context.Context, release string) ([]domain.ArtImage, error)
	Picture(ctx context.Context, release, id string, size int, limit int64) ([]byte, error)
}

// ArtStore keeps the pictures of the music folders.
type ArtStore interface {
	HasFolder(folder string) bool
	SaveArt(folder string, kind domain.ArtKind, pictures [][]byte) error
}

// Art finds covers and booklets and saves them.
type Art struct {
	source   ArtSource
	store    ArtStore
	releases memo[[]domain.ArtRelease]
	lists    memo[[]domain.ArtImage]
}

// NewArt returns the service.
func NewArt(source ArtSource, store ArtStore) *Art {
	return &Art{
		source:   source,
		store:    store,
		releases: memo[[]domain.ArtRelease]{size: keptSearches},
		lists:    memo[[]domain.ArtImage]{size: keptImageLists},
	}
}

// Search returns releases that have pictures of the kind. When time runs out it
// returns what it found.
func (a *Art) Search(ctx context.Context, query string, kind domain.ArtKind) ([]domain.ArtRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, artBudget)
	defer cancel()
	candidates, err := a.releases.get(strings.ToLower(query), func() ([]domain.ArtRelease, error) {
		return a.source.Releases(ctx, query)
	})
	if errors.Is(err, domain.ErrServiceBusy) {
		return nil, domain.ErrServiceBusy
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrNoNetwork, err)
	}
	var found []domain.ArtRelease
	var failed error
	for batch := range slices.Chunk(candidates, artParallel) {
		if len(found) >= maxArtReleases || ctx.Err() != nil {
			break
		}
		images, errs := a.imageLists(ctx, batch)
		for n, release := range batch {
			if errs[n] != nil {
				failed = errs[n]
				continue
			}
			for _, i := range images[n] {
				if (kind == domain.ArtCover && i.Cover || kind == domain.ArtBooklet && i.Booklet) && len(release.Images) < maxArtImages {
					release.Images = append(release.Images, i.ID)
				}
			}
			if len(release.Images) > 0 && len(found) < maxArtReleases {
				found = append(found, release)
			}
		}
	}
	if len(found) == 0 && failed != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrNoNetwork, failed)
	}
	return found, nil
}

// imageLists asks for the pictures of all releases at once, in the same order.
func (a *Art) imageLists(ctx context.Context, releases []domain.ArtRelease) ([][]domain.ArtImage, []error) {
	images := make([][]domain.ArtImage, len(releases))
	errs := make([]error, len(releases))
	var wg sync.WaitGroup
	for n, release := range releases {
		wg.Go(func() {
			images[n], errs[n] = a.lists.get(release.ID, func() ([]domain.ArtImage, error) {
				ctx, cancel := context.WithTimeout(ctx, artRequest)
				defer cancel()
				return a.source.Images(ctx, release.ID)
			})
		})
	}
	wg.Wait()
	return images, errs
}

// Preview returns the small picture.
func (a *Art) Preview(ctx context.Context, release, id string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, artBudget)
	defer cancel()
	return a.picture(ctx, release, id, previewSize, maxPreview)
}

// Download saves the big picture into folder. A booklet picture of two pages is
// saved as two.
func (a *Art) Download(ctx context.Context, folder string, kind domain.ArtKind, release, id string) error {
	if !a.store.HasFolder(folder) {
		return domain.ErrNoSuchFile
	}
	ctx, cancel := context.WithTimeout(ctx, artBudget)
	defer cancel()
	data, err := a.picture(ctx, release, id, pictureSize, maxPicture)
	if err != nil {
		return err
	}
	pages := [][]byte{data}
	if kind == domain.ArtBooklet {
		if pages, err = splitSpread(data); err != nil {
			return err
		}
	}
	return a.store.SaveArt(folder, kind, pages)
}

func (a *Art) picture(ctx context.Context, release, id string, size int, limit int64) ([]byte, error) {
	data, err := a.source.Picture(ctx, release, id, size, limit)
	if err != nil && !errors.Is(err, domain.ErrNoSuchFile) {
		return nil, fmt.Errorf("%w: %v", domain.ErrNoNetwork, err)
	}
	return data, err
}

// splitSpread cuts a JPEG at least 1.8 times as wide as high in the middle, left
// half first. Other pictures are returned as they are.
func splitSpread(data []byte) ([][]byte, error) {
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width*config.Height > maxPixels {
		return nil, fmt.Errorf("not a usable picture: %w", domain.ErrNoSuchFile)
	}
	if config.Width*10 < config.Height*18 {
		return [][]byte{data}, nil
	}
	whole, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read picture: %w", err)
	}
	part, ok := whole.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return [][]byte{data}, nil
	}
	left, right := whole.Bounds(), whole.Bounds()
	left.Max.X = left.Min.X + left.Dx()/2
	right.Min.X = left.Max.X
	var pages [][]byte
	for _, half := range []image.Rectangle{left, right} {
		var page bytes.Buffer
		if err := jpeg.Encode(&page, part.SubImage(half), &jpeg.Options{Quality: 90}); err != nil {
			return nil, fmt.Errorf("write page: %w", err)
		}
		pages = append(pages, page.Bytes())
	}
	return pages, nil
}
