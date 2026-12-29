package server

import (
	"encoding/json"
	"fmt"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

// songsBudget keeps a library.songs reply well under the 256 KiB line limit.
const songsBudget = 192 << 10

// songs returns as many songs from the offset as fit in one reply, at least one.
func (s *Server) songs(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.SongsArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.Offset < 0 {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "offset must be 0 or more"}
	}
	var all []domain.Song
	out := protocol.SongsData{Songs: []json.RawMessage{}}
	if s.opt.Library != nil {
		all, out.Revision = s.opt.Library.Songs()
	}
	out.Total = len(all)
	size := 0
	for _, song := range all[min(args.Offset, len(all)):] {
		b, err := json.Marshal(songData(song))
		if err != nil {
			return nil, nil, fail(err)
		}
		size += len(b) + 1
		if size > songsBudget && len(out.Songs) > 0 {
			break
		}
		out.Songs = append(out.Songs, b)
	}
	return out, nil, nil
}

func songData(s domain.Song) protocol.SongData {
	d := protocol.SongData{
		Path:   s.Path,
		Title:  s.Title,
		Artist: optional(s.Artist),
		Album:  optional(s.Album),
		Genres: s.Genres,
		Year:   optional(s.Year),
		Number: optional(s.Number),
		Added:  s.Added.UnixMilli(),
	}
	if d.Genres == nil {
		d.Genres = []string{}
	}
	if s.Length > 0 {
		ms := s.Length.Milliseconds()
		d.LengthMS = &ms
	}
	return d
}

func (s *Server) playFiles(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.PlayFilesArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if perr := checkPaths(args.Paths); perr != nil {
		return nil, nil, perr
	}
	if args.Index < 0 || args.Index >= len(args.Paths) {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "index is outside paths"}
	}
	if s.opt.Library == nil || !s.opt.Library.Has(args.Paths) {
		return nil, nil, fail(domain.ErrNoSuchFile)
	}
	return state(s.be.PlayFiles(args.Paths, args.Index))
}

func (s *Server) deleteFiles(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.PathsArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if perr := checkPaths(args.Paths); perr != nil {
		return nil, nil, perr
	}
	if s.opt.Library == nil {
		return nil, nil, fail(domain.ErrNoSuchFile)
	}
	if err := s.opt.Library.Delete(args.Paths); err != nil {
		s.log.Warn("delete failed", "error", err)
		return nil, nil, fail(err)
	}
	s.be.Forget(args.Paths)
	return struct{}{}, nil, nil
}

func checkPaths(paths []string) *protocol.Error {
	if len(paths) == 0 || len(paths) > protocol.MaxPaths {
		return &protocol.Error{Code: protocol.CodeInvalidArgs, Message: fmt.Sprintf("1 to %d paths are needed", protocol.MaxPaths)}
	}
	return nil
}

// optional returns nil for a zero value, which is sent as null.
func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}
