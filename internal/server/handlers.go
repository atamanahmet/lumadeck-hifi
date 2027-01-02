package server

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

// maxSeek keeps a position within the range of a duration.
const maxSeek = 100 * time.Hour

func (s *Server) dispatch(line []byte, sub *app.Subscription) (reply []byte, after func()) {
	req, perr := protocol.ParseRequest(line)
	if perr != nil {
		b, _ := protocol.FailReply(req.ID, perr)
		return b, nil
	}
	result, after, perr := s.execute(req, sub)
	if perr != nil {
		b, _ := protocol.FailReply(req.ID, perr)
		return b, nil
	}
	b, err := protocol.OKReply(req.ID, result)
	if err != nil {
		b, _ = protocol.FailReply(req.ID, &protocol.Error{Code: protocol.CodeInternal, Message: "internal error"})
		return b, nil
	}
	return b, after
}

func (s *Server) execute(req protocol.Request, sub *app.Subscription) (any, func(), *protocol.Error) {
	switch req.Cmd {
	case "hello":
		return protocol.HelloData{
			Server:   protocol.ServerInfo{Name: s.opt.Name, Version: s.opt.Version},
			Versions: []int{protocol.Version},
		}, nil, nil
	case "subscribe":
		return s.subscribe(req, sub)
	case "player.state":
		return s.stateData(s.be.State()), nil, nil
	case "player.play":
		return s.play(req)
	case "player.pause":
		return s.state(s.be.Pause())
	case "player.stop":
		return s.state(s.be.Stop())
	case "player.next":
		return s.state(s.be.Next())
	case "player.prev":
		return s.state(s.be.Prev())
	case "player.seek":
		return s.seek(req)
	case "player.volume":
		return s.volume(req)
	case "player.volume_max":
		return s.volumeMax(req)
	case "player.volume_range":
		return s.volumeRange(req)
	case "player.shuffle":
		return s.shuffle(req)
	case "drive.eject":
		if _, err := s.be.Eject(); err != nil {
			return nil, nil, fail(err)
		}
		return struct{}{}, nil, nil
	case "disc.get":
		d, ok := s.be.Disc()
		if !ok {
			return nil, nil, fail(domain.ErrNoDisc)
		}
		return discData(&d), nil, nil
	case "disc.cover":
		img, err := s.be.Cover()
		if err != nil {
			return nil, nil, fail(err)
		}
		return protocol.CoverData{Mime: http.DetectContentType(img), Data: img}, nil, nil
	case "disc.select":
		return s.selectRelease(req)
	case "library.songs":
		return s.songs(req)
	case "library.play":
		return s.playFiles(req)
	case "library.delete":
		return s.deleteFiles(req)
	case "art.search", "art.preview", "art.download":
		return s.art(req)
	case "lyrics.get":
		return s.lyrics(req)
	case "lyrics.shift":
		return s.shiftLyrics(req)
	case "library.rename":
		return s.renameFile(req)
	case "library.files":
		return s.files(req)
	case "library.move":
		return s.moveFiles(req)
	case "library.mkdir":
		return s.makeFolder(req)
	case "playlist.get", "playlist.add", "playlist.remove":
		return s.playlist(req)
	}
	return nil, nil, &protocol.Error{Code: protocol.CodeUnknownCommand, Message: fmt.Sprintf("unknown command %q", req.Cmd)}
}

func (s *Server) subscribe(req protocol.Request, sub *app.Subscription) (any, func(), *protocol.Error) {
	var args protocol.SubscribeArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	topics := app.AllTopics
	if args.Topics != nil {
		topics = 0
		for _, name := range *args.Topics {
			switch name {
			case protocol.TopicState:
				topics |= app.TopicState
			case protocol.TopicPosition:
				topics |= app.TopicPosition
			case protocol.TopicDisc:
				topics |= app.TopicDisc
			case protocol.TopicLibrary:
				topics |= app.TopicLibrary
			}
		}
	}
	return struct{}{}, func() { s.be.SetTopics(sub, topics) }, nil
}

func (s *Server) play(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.PlayArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	track := 0
	if args.Track != nil {
		if *args.Track < 1 {
			return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "track starts at 1"}
		}
		track = *args.Track
	}
	return s.state(s.be.Play(track))
}

func (s *Server) selectRelease(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.SelectArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	id := ""
	if args.Release != nil {
		id = *args.Release
	}
	d, err := s.be.SelectRelease(id)
	if err != nil {
		return nil, nil, fail(err)
	}
	return discData(&d), nil, nil
}

func (s *Server) seek(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.SeekArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.PositionMS == nil || *args.PositionMS < 0 || *args.PositionMS > maxSeek.Milliseconds() {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "position_ms is required, 0 or more"}
	}
	return s.state(s.be.Seek(time.Duration(*args.PositionMS) * time.Millisecond))
}

func (s *Server) volume(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.VolumeArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.Level == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "level is required"}
	}
	return s.state(s.be.SetVolume(*args.Level))
}

func (s *Server) volumeMax(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.VolumeMaxArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.Max == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "max is needed"}
	}
	return s.state(s.be.SetVolumeMax(*args.Max))
}

func (s *Server) shuffle(req protocol.Request) (any, func(), *protocol.Error) {
	var args protocol.ShuffleArgs
	if perr := protocol.DecodeArgs(req.Args, &args); perr != nil {
		return nil, nil, perr
	}
	if args.Enabled == nil {
		return nil, nil, &protocol.Error{Code: protocol.CodeInvalidArgs, Message: "enabled is required"}
	}
	return s.state(s.be.SetShuffle(*args.Enabled))
}

func (s *Server) state(st domain.State, err error) (any, func(), *protocol.Error) {
	if err != nil {
		return nil, nil, fail(err)
	}
	return s.stateData(st), nil, nil
}

func fail(err error) *protocol.Error {
	code := codeOf(err)
	if code == protocol.CodeInternal {
		return &protocol.Error{Code: code, Message: "internal error"}
	}
	return &protocol.Error{Code: code, Message: err.Error()}
}

func codeOf(err error) string {
	switch {
	case errors.Is(err, domain.ErrNoDisc):
		return protocol.CodeNoDisc
	case errors.Is(err, domain.ErrNoSuchTrack):
		return protocol.CodeNoSuchTrack
	case errors.Is(err, domain.ErrBusy):
		return protocol.CodeBusy
	case errors.Is(err, domain.ErrDriveLost):
		return protocol.CodeDriveLost
	case errors.Is(err, domain.ErrDriveNotAnswering):
		return protocol.CodeDriveNotAnswering
	case errors.Is(err, domain.ErrPlayerUnavailable):
		return protocol.CodePlayerUnavailable
	case errors.Is(err, domain.ErrInvalidVolume), errors.Is(err, domain.ErrInvalidVolumeMax), errors.Is(err, domain.ErrNoRelease):
		return protocol.CodeInvalidArgs
	case errors.Is(err, domain.ErrNoCover):
		return protocol.CodeNoCover
	case errors.Is(err, domain.ErrNoSuchFile):
		return protocol.CodeNoSuchFile
	case errors.Is(err, domain.ErrNameTaken):
		return protocol.CodeNameTaken
	case errors.Is(err, domain.ErrNoNetwork):
		return protocol.CodeNoNetwork
	case errors.Is(err, domain.ErrServiceBusy), errors.Is(err, domain.ErrLyricsBusy):
		return protocol.CodeServiceBusy
	case errors.Is(err, domain.ErrNotSeekable):
		return protocol.CodeNotSeekable
	case errors.Is(err, domain.ErrPlaylistFull):
		return protocol.CodePlaylistFull
	}
	return protocol.CodeInternal
}

func (s *Server) stateData(st domain.State) protocol.StateData {
	d := protocol.StateData{
		Status:     statusName(st.Status),
		PositionMS: st.Position.Milliseconds(),
		Volume:     st.Volume,
		VolumeMax:  st.VolumeMax,
		Shuffle:    st.Shuffle,
		Drive:      driveName(st.Drive),
		Source:     protocol.SourceCD,
		Path:       optional(st.Path),
	}
	if st.Path != "" {
		d.Source = protocol.SourceFiles
		d.Song = s.songRef(st.Path)
		if d.Song != nil && d.Song.LengthMS == nil {
			d.Song.LengthMS = optional(st.Length.Milliseconds())
		}
	}
	if st.Track > 0 {
		d.Track = &st.Track
	}
	if st.DiscID != "" {
		d.DiscID = &st.DiscID
	}
	if st.Err != nil {
		d.Error = &protocol.ErrorData{Code: codeOf(st.Err), Message: st.Err.Error()}
	}
	return d
}

// songRef returns what a client shows of a song, or nil when it is gone.
func (s *Server) songRef(path string) *protocol.SongRef {
	if s.opt.Library == nil {
		return nil
	}
	song, ok := s.opt.Library.Song(path)
	if !ok {
		return nil
	}
	return &protocol.SongRef{
		Title:    song.Title,
		Artist:   optional(song.Artist),
		Album:    optional(song.Album),
		LengthMS: optional(song.Length.Milliseconds()),
	}
}

func statusName(s domain.Status) string {
	switch s {
	case domain.StatusStopped:
		return "stopped"
	case domain.StatusLoading:
		return "loading"
	case domain.StatusPlaying:
		return "playing"
	case domain.StatusPaused:
		return "paused"
	}
	return "stopped"
}

func driveName(d domain.DriveState) string {
	switch d {
	case domain.DriveReady:
		return "ready"
	case domain.DriveNoDisc:
		return "no_disc"
	case domain.DriveReading:
		return "reading"
	case domain.DriveLost:
		return "lost"
	case domain.DriveNotAnswering:
		return "not_answering"
	}
	return "no_disc"
}

func discData(d *domain.Disc) protocol.DiscData {
	out := protocol.DiscData{
		Tracks:     []protocol.TrackData{},
		Metadata:   protocol.MetadataNone,
		Candidates: []protocol.CandidateData{},
	}
	if d == nil {
		return out
	}
	id := d.ID
	out.DiscID = &id
	var rel *domain.Release
	if m := d.Meta; m.Status == domain.MetaFound {
		rel = &m.Releases[m.Selected]
		out.Album = &protocol.AlbumData{Release: rel.ID, Title: rel.Title, Artist: rel.Artist, Year: yearPtr(rel.Year)}
		out.HasCover = m.HasCover
		if len(m.Releases) > 1 {
			for _, r := range m.Releases {
				out.Candidates = append(out.Candidates, protocol.CandidateData{Release: r.ID, Title: r.Title, Artist: r.Artist, Year: yearPtr(r.Year)})
			}
		}
	}
	if d.Meta.Status != 0 {
		out.Metadata = d.Meta.Status.String()
	}
	for i, t := range d.Tracks {
		td := protocol.TrackData{
			Number:   t.Number,
			LengthMS: t.Length.Milliseconds(),
			Title:    fmt.Sprintf("Track %d", t.Number),
		}
		if rel != nil && i < len(rel.Tracks) {
			td.Title = rel.Tracks[i].Title
			if a := rel.Tracks[i].Artist; a != "" {
				td.Artist = &a
			}
		}
		out.Tracks = append(out.Tracks, td)
	}
	return out
}

func yearPtr(y int) *int {
	if y == 0 {
		return nil
	}
	return &y
}
