package server

import (
	"encoding/json"
	"path"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

// files returns as many entries of a folder from the offset as fit in one reply.
func (s *Server) files(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.FilesArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.Offset < 0 {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "offset must be 0 or more"}
	}
	if s.opt.Library == nil {
		return nil, nil, fail(domain.ErrNoSuchFile)
	}
	all, err := s.opt.Library.Files(args.Folder)
	if err != nil {
		return nil, nil, fail(err)
	}
	out := protocol.FilesData{Entries: []json.RawMessage{}, Total: len(all)}
	size := 0
	for _, entry := range all[min(args.Offset, len(all)):] {
		b, err := json.Marshal(protocol.FileData{Name: entry.Name, Dir: entry.Dir, Size: entry.Size})
		if err != nil {
			return nil, nil, fail(err)
		}
		size += len(b) + 1
		if size > songsBudget && len(out.Entries) > 0 {
			break
		}
		out.Entries = append(out.Entries, b)
	}
	return out, nil, nil
}

func (s *Server) moveFiles(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.MoveArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if perr := checkPaths(args.Paths); perr != nil {
		return nil, nil, perr
	}
	for _, p := range args.Paths {
		if domain.Covers([]string{p}, args.To) {
			return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "a folder cannot move into itself"}
		}
	}
	if s.opt.Library == nil {
		return nil, nil, fail(domain.ErrNoSuchFile)
	}
	moved, err := s.opt.Library.Move(args.Paths, args.To)
	for _, move := range moved {
		s.renamed(move[0], move[1])
	}
	if err != nil {
		if codeOf(err) == protocol.CodeInternal {
			s.log.Warn("move failed", "error", err)
		}
		return nil, nil, fail(err)
	}
	return struct{}{}, nil, nil
}

func (s *Server) makeFolder(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.MkdirArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if !domain.ValidName(path.Base(args.Path)) {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "a folder name is needed"}
	}
	if s.opt.Library == nil {
		return nil, nil, fail(domain.ErrNoSuchFile)
	}
	if err := s.opt.Library.Mkdir(args.Path); err != nil {
		if codeOf(err) == protocol.CodeInternal {
			s.log.Warn("folder not made", "error", err)
		}
		return nil, nil, fail(err)
	}
	return struct{}{}, nil, nil
}
