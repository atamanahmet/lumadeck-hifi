package server

import (
	"context"
	"errors"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

// Lyrics gives and moves the timed lines of a song.
type Lyrics interface {
	Of(ctx context.Context, song domain.Song) ([]domain.LyricLine, time.Duration, error)
	Shift(song domain.Song, shift time.Duration) ([]domain.LyricLine, time.Duration, error)
}

// lyrics handles lyrics.get. It blocks only its own connection.
func (s *Server) lyrics(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.LyricsArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	song, perr := s.lyricsSong(args.Path)
	if perr != nil {
		return nil, nil, perr
	}
	lines, shift, err := s.opt.Lyrics.Of(context.Background(), song)
	if err != nil {
		s.log.Warn("lyrics not found", "path", song.Path, "error", err)
		return nil, nil, fail(err)
	}
	return lyricsData(lines, shift), nil, nil
}

// shiftLyrics handles lyrics.shift.
func (s *Server) shiftLyrics(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.LyricsShiftArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.MS == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "ms is needed"}
	}
	song, perr := s.lyricsSong(args.Path)
	if perr != nil {
		return nil, nil, perr
	}
	limit := int(domain.MaxLyricShift.Milliseconds())
	if *args.MS < -limit || *args.MS > limit {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: domain.ErrInvalidShift.Error()}
	}
	lines, shift, err := s.opt.Lyrics.Shift(song, time.Duration(*args.MS)*time.Millisecond)
	if err != nil {
		if !errors.Is(err, domain.ErrNoSuchFile) {
			s.log.Warn("lyrics not moved", "path", song.Path, "error", err)
		}
		return nil, nil, fail(err)
	}
	return lyricsData(lines, shift), nil, nil
}

func (s *Server) lyricsSong(path string) (domain.Song, *protocol.Error) {
	var song domain.Song
	var found bool
	if s.opt.Library != nil {
		song, found = s.opt.Library.Song(path)
	}
	if !found || s.opt.Lyrics == nil {
		return song, fail(domain.ErrNoSuchFile)
	}
	return song, nil
}

func lyricsData(lines []domain.LyricLine, shift time.Duration) protocol.LyricsData {
	out := protocol.LyricsData{Lines: []protocol.LyricLineData{}, ShiftMS: shift.Milliseconds()}
	for _, line := range lines {
		out.Lines = append(out.Lines, protocol.LyricLineData{MS: line.At.Milliseconds(), Text: line.Text})
	}
	return out
}
