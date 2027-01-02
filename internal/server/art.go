package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

const maxQuery = 200

// Art finds and saves pictures. Without one the network is turned off.
type Art interface {
	Search(ctx context.Context, query string, kind domain.ArtKind) ([]domain.ArtRelease, error)
	Preview(ctx context.Context, release, id string) ([]byte, error)
	Download(ctx context.Context, folder string, kind domain.ArtKind, release, id string) error
}

// art handles art.search, art.preview and art.download. They block only their
// own connection.
func (s *Server) art(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.ArtArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	kind := map[string]domain.ArtKind{"cover": domain.ArtCover, "booklet": domain.ArtBooklet}[args.Kind]
	query := strings.TrimSpace(args.Query)
	var valid bool
	switch req.Cmd {
	case "art.search":
		valid = kind != 0 && query != "" && len(query) <= maxQuery
	case "art.preview":
		valid = domain.ValidImage(args.Release, args.ID)
	case "art.download":
		valid = kind != 0 && args.Folder != "" && domain.ValidImage(args.Release, args.ID)
	}
	if !valid {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "args are not valid for this command"}
	}
	if s.opt.Art == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeNoNetwork, Message: "network lookup is turned off"}
	}
	var result any = struct{}{}
	var err error
	switch req.Cmd {
	case "art.search":
		var found []domain.ArtRelease
		found, err = s.opt.Art.Search(context.Background(), query, kind)
		result = artData(found)
	case "art.preview":
		var data []byte
		data, err = s.opt.Art.Preview(context.Background(), args.Release, args.ID)
		result = protocol.CoverData{Mime: http.DetectContentType(data), Data: data}
	default:
		err = s.opt.Art.Download(context.Background(), args.Folder, kind, args.Release, args.ID)
	}
	if err != nil {
		s.log.Warn("picture command failed", "cmd", req.Cmd, "error", err)
		return nil, nil, fail(err)
	}
	return result, nil, nil
}

func artData(found []domain.ArtRelease) protocol.ArtSearchData {
	out := protocol.ArtSearchData{Releases: []protocol.ArtReleaseData{}}
	for _, r := range found {
		release := protocol.ArtReleaseData{ID: r.ID, Title: r.Title, Format: r.Format, Country: r.Country, Date: r.Date, Label: r.Label}
		for _, id := range r.Images {
			release.Images = append(release.Images, protocol.ArtImageData{ID: id})
		}
		out.Releases = append(out.Releases, release)
	}
	return out
}
