package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const (
	searchLimit  = 20
	maxImageList = 1 << 20
	maxRedirects = 10
)

// trustedRedirect allows a redirect only to the same host or to the archives.
func trustedRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	switch host := req.URL.Hostname(); {
	case host == via[0].URL.Hostname(), host == "archive.org", strings.HasSuffix(host, ".archive.org"),
		host == "coverartarchive.org", host == "musicbrainz.org":
		return nil
	default:
		return fmt.Errorf("redirect to %q refused", host)
	}
}

// Releases finds releases by free text, such as artist and album.
func (c *Client) Releases(ctx context.Context, query string) ([]domain.ArtRelease, error) {
	address := c.mbURL + "/ws/2/release?fmt=json&dismax=true&limit=" + strconv.Itoa(searchLimit) + "&query=" + url.QueryEscape(query)
	body, status, err := c.musicBrainz(ctx, address)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("musicbrainz answered %d", status)
	}
	var resp struct {
		Releases []struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Country string `json:"country"`
			Date    string `json:"date"`
			Media   []struct {
				Format string `json:"format"`
			} `json:"media"`
			LabelInfo []struct {
				Label struct {
					Name string `json:"name"`
				} `json:"label"`
			} `json:"label-info"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("musicbrainz answer: %w", err)
	}
	var out []domain.ArtRelease
	for _, r := range resp.Releases {
		if !idPattern.MatchString(r.ID) {
			continue
		}
		release := domain.ArtRelease{ID: r.ID, Title: r.Title, Country: r.Country, Date: r.Date}
		if len(r.Media) > 0 {
			release.Format = r.Media[0].Format
		}
		if len(r.LabelInfo) > 0 {
			release.Label = r.LabelInfo[0].Label.Name
		}
		out = append(out, release)
	}
	return out, nil
}

// Images lists the pictures of a release, none when the archive has no entry.
func (c *Client) Images(ctx context.Context, release string) ([]domain.ArtImage, error) {
	body, status, err := c.get(ctx, c.caaURL+"/release/"+url.PathEscape(release), maxImageList)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("cover archive answered %d", status)
	}
	var resp struct {
		Images []struct {
			ID    json.Number `json:"id"`
			Types []string    `json:"types"`
		} `json:"images"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("cover archive answer: %w", err)
	}
	var out []domain.ArtImage
	for _, i := range resp.Images {
		image := domain.ArtImage{ID: strings.Trim(i.ID.String(), `"`)}
		for _, kind := range i.Types {
			image.Cover = image.Cover || kind == "Front"
			image.Booklet = image.Booklet || kind == "Booklet"
		}
		out = append(out, image)
	}
	return out, nil
}

// Picture downloads a picture that fits in a square of size pixels. A missing or
// too big picture is domain.ErrNoSuchFile.
func (c *Client) Picture(ctx context.Context, release, id string, size int, limit int64) ([]byte, error) {
	if !domain.ValidImage(release, id) {
		return nil, domain.ErrNoSuchFile
	}
	body, status, err := c.get(ctx, fmt.Sprintf("%s/release/%s/%s-%d", c.caaURL, release, id, size), limit)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound || status == http.StatusOK && int64(len(body)) > limit {
		return nil, domain.ErrNoSuchFile
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("cover archive answered %d", status)
	}
	return body, nil
}
