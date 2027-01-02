package metadata

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

func TestArtReadsTheRepliesOfBothServices(t *testing.T) {
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws/2/release":
			if asked++; asked == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Write([]byte(`{"releases":[{"id":"r1","title":"T","country":"GB","date":"1987","media":[{"format":"CD"}],"label-info":[{"label":{"name":"L"}}]}]}`))
		case "/release/r1":
			w.Write([]byte(`{"images":[{"id":829521842,"types":["Front","Booklet"]}]}`))
		default:
			http.Redirect(w, r, "https://example.com/x.jpg", http.StatusTemporaryRedirect)
		}
	}))
	defer server.Close()
	c := NewClient("test", 1<<10)
	c.mbURL, c.caaURL, c.gap = server.URL, server.URL, 0

	releases, err := c.Releases(context.Background(), "a b")
	if err != nil || len(releases) != 1 || releases[0].Format != "CD" || releases[0].Label != "L" {
		t.Fatalf("Releases = %+v, %v", releases, err)
	}
	images, err := c.Images(context.Background(), "r1")
	if err != nil || len(images) != 1 || images[0].ID != "829521842" || !images[0].Cover || !images[0].Booklet {
		t.Errorf("Images = %+v, %v", images, err)
	}
	if _, err := c.Picture(context.Background(), "76df3287-6cda-33eb-8e9a-044b5e15ffdd", "1", 250, 1<<10); err == nil {
		t.Error("Picture followed a redirect to another host")
	}
}

func TestSearchGivesUpOnAServiceThatStaysBusy(t *testing.T) {
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	c := NewClient("test", 1<<10)
	c.mbURL, c.gap = server.URL, 0

	if _, err := c.Releases(context.Background(), "q"); !errors.Is(err, domain.ErrServiceBusy) || asked != busyTries {
		t.Errorf("Releases = %v after %d requests, want busy after %d", err, asked, busyTries)
	}
}
