package server

import (
	"encoding/json"
	"fmt"
	"path"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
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
		data := songData(song)
		if s.opt.Plays != nil {
			data.Plays = s.opt.Plays.Of(song.Path)
		}
		b, err := json.Marshal(data)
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
	return s.state(s.be.PlayFiles(args.Paths, args.Index))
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
	if s.opt.Playlist != nil {
		s.opt.Playlist.Forget(args.Paths)
	}
	if s.opt.Plays != nil {
		s.opt.Plays.Forget(args.Paths)
	}
	return struct{}{}, nil, nil
}

func (s *Server) renameFile(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.RenameArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.Path == "" || !domain.ValidName(args.Name) {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "a path and a new name are needed"}
	}
	if s.opt.Library == nil {
		return nil, nil, fail(domain.ErrNoSuchFile)
	}
	to := path.Join(path.Dir(args.Path), args.Name)
	if err := s.opt.Library.Rename(args.Path, to); err != nil {
		if codeOf(err) == protocol.CodeInternal {
			s.log.Warn("rename failed", "error", err)
		}
		return nil, nil, fail(err)
	}
	s.renamed(args.Path, to)
	return struct{}{}, nil, nil
}

// renamed gives the play counts, the queue and the playlist a new path.
func (s *Server) renamed(from, to string) {
	if s.opt.Plays != nil {
		s.opt.Plays.Rename(from, to)
	}
	s.be.Rename(from, to)
	if s.opt.Playlist != nil {
		s.opt.Playlist.Rename(from, to)
	}
}

// playlist handles playlist.get, playlist.add and playlist.remove.
func (s *Server) playlist(req protocol.Request) (any, func(), *protocol.Error) {
	if s.opt.Playlist == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeUnknownCommand, Message: "there is no playlist"}
	}
	var paths []string
	var err error
	if req.Cmd == "playlist.get" {
		paths, err = s.opt.Playlist.Paths()
	} else {
		var args protocol.PathsArgs
		if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
			return nil, nil, perr
		}
		if perr := checkPaths(args.Paths); perr != nil {
			return nil, nil, perr
		}
		switch {
		case req.Cmd == "playlist.remove":
			paths, err = s.opt.Playlist.Remove(args.Paths)
		case s.opt.Library == nil || !s.opt.Library.Has(args.Paths):
			err = domain.ErrNoSuchFile
		default:
			paths, err = s.opt.Playlist.Add(args.Paths)
		}
	}
	if err != nil {
		if codeOf(err) == protocol.CodeInternal {
			s.log.Warn("playlist failed", "error", err)
		}
		return nil, nil, fail(err)
	}
	return protocol.PlaylistData{Paths: append([]string{}, paths...)}, nil, nil
}

func libraryData(i app.LibraryInfo) protocol.LibraryData {
	d := protocol.LibraryData{Revision: i.Revision, PlaylistRevision: i.PlaylistRevision}
	if i.Played != nil {
		d.Played = &protocol.PlayedData{Path: i.Played.Path, Plays: i.Played.Plays}
	}
	return d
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
