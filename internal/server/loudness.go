package server

import (
	"context"
	"errors"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

// Loudness reads and sets the volume range.
type Loudness interface {
	Range() domain.VolumeRange
	SetRange(ctx context.Context, r domain.VolumeRange) error
}

// volumeRange handles player.volume_range. Without args it only reads.
func (s *Server) volumeRange(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.VolumeRangeArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if s.opt.Loudness == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeUnknownCommand, Message: "volume range is not available"}
	}
	if args.MinDB != nil || args.MaxDB != nil {
		if args.MinDB == nil || args.MaxDB == nil {
			return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "min_db and max_db go together"}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err := s.opt.Loudness.SetRange(ctx, domain.VolumeRange{MinDB: *args.MinDB, MaxDB: *args.MaxDB})
		if errors.Is(err, domain.ErrInvalidRange) {
			return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: err.Error()}
		}
		if err != nil {
			return nil, nil, fail(err)
		}
	}
	r := s.opt.Loudness.Range()
	return protocol.VolumeRangeData{MinDB: r.MinDB, MaxDB: r.MaxDB}, nil, nil
}
