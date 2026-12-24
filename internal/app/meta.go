package app

import (
	"context"
	"errors"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

const lookupTimeout = 20 * time.Second

// Option changes how a Service is built.
type Option func(*Service)

// WithMetadata turns on name and cover lookup for discs.
func WithMetadata(src MetaSource, cache MetaCache) Option {
	return func(s *Service) {
		s.metaSrc = src
		s.metaCache = cache
		s.metaReq = make(chan domain.Disc, 1)
	}
}

// discMeta is the metadata of the current disc and its cover.
type discMeta struct {
	discID string
	meta   domain.Metadata
	cover  []byte
}

// SelectRelease picks one of the matching releases of the current disc.
func (s *Service) SelectRelease(id string) (domain.Disc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.player.Disc()
	if !ok {
		return domain.Disc{}, domain.ErrNoDisc
	}
	idx := -1
	if s.meta.meta.Status == domain.MetaFound {
		for i, r := range s.meta.meta.Releases {
			if r.ID == id {
				idx = i
			}
		}
	}
	if idx < 0 {
		return domain.Disc{}, domain.ErrNoRelease
	}
	if err := s.metaCache.Save(d.ID, s.meta.meta.Releases, id); err != nil {
		s.log.Warn("choice not saved", "error", err)
	}
	s.meta.meta.Selected = idx
	s.meta.meta.HasCover = false
	s.meta.cover = nil
	s.publishDiscLocked()
	s.queueMetaLocked(d)
	return *s.discLocked(), nil
}

// Cover returns the cover image of the current disc.
func (s *Service) Cover() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.player.Disc(); !ok {
		return nil, domain.ErrNoDisc
	}
	if len(s.meta.cover) == 0 {
		return nil, domain.ErrNoCover
	}
	return s.meta.cover, nil
}

func (s *Service) startMetaLocked() {
	s.meta = discMeta{}
	d, ok := s.player.Disc()
	if !ok {
		return
	}
	s.meta.discID = d.ID
	if s.metaSrc == nil {
		s.meta.meta.Status = domain.MetaNone
		return
	}
	s.meta.meta.Status = domain.MetaPending
	s.queueMetaLocked(d)
}

func (s *Service) queueMetaLocked(d domain.Disc) {
	select {
	case <-s.metaReq:
	default:
	}
	s.metaReq <- d
}

func (s *Service) publishDiscLocked() {
	d := s.discLocked()
	for sub := range s.subs {
		sub.putDisc(d)
	}
}

func (s *Service) metaLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-s.metaReq:
			s.resolve(ctx, d)
		}
	}
}

func (s *Service) resolve(ctx context.Context, d domain.Disc) {
	releases, selected, ok := s.metaCache.Load(d.ID)
	if !ok {
		lctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		found, err := s.metaSrc.Lookup(lctx, d)
		cancel()
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			s.log.Warn("metadata lookup failed", "error", err)
			s.setStatus(d.ID, domain.MetaFailed)
			return
		case len(found) == 0:
			s.setStatus(d.ID, domain.MetaNone)
			return
		}
		releases, selected = found, found[0].ID
		if err := s.metaCache.Save(d.ID, releases, selected); err != nil {
			s.log.Warn("metadata not cached", "error", err)
		}
	}
	idx := 0
	for i, r := range releases {
		if r.ID == selected {
			idx = i
		}
	}
	if !s.setReleases(d.ID, releases, idx) {
		return
	}
	release := releases[idx].ID
	cover, ok := s.metaCache.LoadCover(release)
	if !ok {
		cover = s.fetchCover(ctx, release)
	}
	s.setCover(d.ID, release, cover)
}

func (s *Service) fetchCover(ctx context.Context, release string) []byte {
	cctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	data, err := s.metaSrc.Cover(cctx, release)
	if err != nil {
		if !errors.Is(err, domain.ErrNoCover) {
			s.log.Warn("cover lookup failed", "error", err)
		}
		data = nil
	}
	if err := s.metaCache.SaveCover(release, data); err != nil {
		s.log.Warn("cover not cached", "error", err)
	}
	return data
}

func (s *Service) setStatus(discID string, st domain.MetaStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.meta.discID != discID {
		return
	}
	s.meta.meta.Status = st
	s.publishDiscLocked()
}

func (s *Service) setReleases(discID string, releases []domain.Release, idx int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.meta.discID != discID {
		return false
	}
	s.meta.meta = domain.Metadata{Status: domain.MetaFound, Releases: releases, Selected: idx}
	s.meta.cover = nil
	s.publishDiscLocked()
	return true
}

func (s *Service) setCover(discID, release string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := &s.meta
	if m.discID != discID || m.meta.Status != domain.MetaFound || m.meta.Releases[m.meta.Selected].ID != release {
		return
	}
	m.cover = data
	m.meta.HasCover = len(data) > 0
	s.publishDiscLocked()
}
