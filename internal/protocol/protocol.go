// Package protocol holds the wire format of docs/protocol.md. It imports nothing from this project.
package protocol

import (
	"encoding/json"
	"fmt"
)

// Version is the protocol version this code speaks.
const Version = 1

// Error codes. Clients match on these, never on messages.
const (
	CodeBadRequest         = "bad_request"
	CodeUnsupportedVersion = "unsupported_version"
	CodeUnknownCommand     = "unknown_command"
	CodeInvalidArgs        = "invalid_args"
	CodeBusy               = "busy"
	CodeNoDisc             = "no_disc"
	CodeNoSuchTrack        = "no_such_track"
	CodeDriveLost          = "drive_lost"
	CodeDriveNotAnswering  = "drive_not_answering"
	CodePlayerUnavailable  = "player_unavailable"
	CodeNoCover            = "no_cover"
	CodeNoSuchFile         = "no_such_file"
	CodeNameTaken          = "name_taken"
	CodeNoNetwork          = "no_network"
	CodeServiceBusy        = "service_busy"
	CodePlaylistFull       = "playlist_full"
	CodeNotSeekable        = "not_seekable"
	CodeInternal           = "internal"
)

// Error is the error object of a failed reply.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Request is a parsed request line. Args is the raw args object, or nil.
type Request struct {
	ID   string
	Cmd  string
	Args json.RawMessage
}

// ParseRequest checks one request line. When it fails, the returned request
// holds the id if the line had a usable one, so the reply can carry it.
func ParseRequest(line []byte) (Request, *Error) {
	var raw struct {
		V    *int            `json:"v"`
		ID   *string         `json:"id"`
		Cmd  *string         `json:"cmd"`
		Args json.RawMessage `json:"args"`
	}
	var req Request
	if err := json.Unmarshal(line, &raw); err != nil {
		return req, &Error{Code: CodeBadRequest, Message: "invalid JSON"}
	}
	if raw.ID == nil || *raw.ID == "" {
		return req, &Error{Code: CodeBadRequest, Message: "id is missing or empty"}
	}
	req.ID = *raw.ID
	if raw.V == nil {
		return req, &Error{Code: CodeBadRequest, Message: "v is missing"}
	}
	if *raw.V != Version {
		return req, &Error{
			Code:    CodeUnsupportedVersion,
			Message: fmt.Sprintf("version %d is not supported", *raw.V),
			Data:    map[string][]int{"supported": {Version}},
		}
	}
	if raw.Cmd == nil || *raw.Cmd == "" {
		return req, &Error{Code: CodeBadRequest, Message: "cmd is missing or empty"}
	}
	req.Cmd = *raw.Cmd
	req.Args = raw.Args
	return req, nil
}

// DecodeArgs reads the args of a request into dst. Missing args leave dst unchanged.
func DecodeArgs(args json.RawMessage, dst any) *Error {
	if len(args) == 0 || string(args) == "null" {
		return nil
	}
	if err := json.Unmarshal(args, dst); err != nil {
		return &Error{Code: CodeInvalidArgs, Message: "args are not valid for this command"}
	}
	return nil
}

// PlayArgs are the args of player.play. A nil Track means resume or start.
type PlayArgs struct {
	Track *int `json:"track"`
}

// SeekArgs are the args of player.seek.
type SeekArgs struct {
	PositionMS *int64 `json:"position_ms"`
}

// VolumeArgs are the args of player.volume.
type VolumeArgs struct {
	Level *int `json:"level"`
}

// VolumeMaxArgs are the args of player.volume_max.
type VolumeMaxArgs struct {
	Max *int `json:"max"`
}

// VolumeRangeArgs are the args of player.volume_range. Both are left out to read.
type VolumeRangeArgs struct {
	MinDB *int `json:"min_db,omitempty"`
	MaxDB *int `json:"max_db,omitempty"`
}

// VolumeRangeData is the result of player.volume_range.
type VolumeRangeData struct {
	MinDB int `json:"min_db"`
	MaxDB int `json:"max_db"`
}

// ShuffleArgs are the args of player.shuffle.
type ShuffleArgs struct {
	Enabled *bool `json:"enabled"`
}

// SelectArgs are the args of disc.select.
type SelectArgs struct {
	Release *string `json:"release"`
}

// CoverData is the result of disc.cover. Data is base64 on the wire.
type CoverData struct {
	Mime string `json:"mime"`
	Data []byte `json:"data"`
}

// SubscribeArgs are the args of subscribe. A nil Topics means all topics.
type SubscribeArgs struct {
	Topics *[]string `json:"topics"`
}

// ErrorData is the error part of a state.
type ErrorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// StateData is the player state on the wire.
type StateData struct {
	Status     string     `json:"status"`
	Track      *int       `json:"track"`
	PositionMS int64      `json:"position_ms"`
	Volume     int        `json:"volume"`
	VolumeMax  int        `json:"volume_max"`
	Shuffle    bool       `json:"shuffle"`
	Drive      string     `json:"drive"`
	DiscID     *string    `json:"disc_id"`
	Error      *ErrorData `json:"error"`
	Source     string     `json:"source"`
	Path       *string    `json:"path"`
	Song       *SongRef   `json:"song"`
}

// SongRef names the file that is loading, playing or paused.
type SongRef struct {
	Title    string  `json:"title"`
	Artist   *string `json:"artist"`
	Album    *string `json:"album"`
	LengthMS *int64  `json:"length_ms"`
}

// Topic names for subscribe, and the names of the events.
const (
	TopicState    = "state"
	TopicPosition = "position"
	TopicDisc     = "disc"
	TopicLibrary  = "library"
)

// Metadata states of a disc.
const (
	MetadataPending = "pending"
	MetadataFound   = "found"
	MetadataNone    = "none"
	MetadataFailed  = "failed"
)

// TrackData is one track of a disc on the wire.
type TrackData struct {
	Number   int     `json:"number"`
	LengthMS int64   `json:"length_ms"`
	Title    string  `json:"title"`
	Artist   *string `json:"artist"`
}

// AlbumData is the album of a disc on the wire.
type AlbumData struct {
	Release string `json:"release"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Year    *int   `json:"year"`
}

// CandidateData is one possible release when several match a disc.
type CandidateData struct {
	Release string `json:"release"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Year    *int   `json:"year"`
}

// DiscData is a disc on the wire. With no disc, DiscID is nil and Tracks is empty.
type DiscData struct {
	DiscID     *string         `json:"disc_id"`
	Tracks     []TrackData     `json:"tracks"`
	Album      *AlbumData      `json:"album"`
	Metadata   string          `json:"metadata"`
	Candidates []CandidateData `json:"candidates"`
	HasCover   bool            `json:"has_cover"`
}

// SongsArgs are the args of library.songs.
type SongsArgs struct {
	Offset int `json:"offset"`
}

// SongData is one song on the wire.
type SongData struct {
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Artist   *string  `json:"artist"`
	Album    *string  `json:"album"`
	Genres   []string `json:"genres"`
	Year     *int     `json:"year"`
	Number   *int     `json:"number"`
	LengthMS *int64   `json:"length_ms"`
	Plays    int      `json:"plays"`
	Added    int64    `json:"added"`
}

// SongsData is the result of library.songs. Each song is an encoded SongData.
type SongsData struct {
	Songs    []json.RawMessage `json:"songs"`
	Total    int               `json:"total"`
	Revision int64             `json:"revision"`
}

// LibraryData is the data of a library event.
type LibraryData struct {
	Revision         int64       `json:"revision"`
	PlaylistRevision int64       `json:"playlist_revision"`
	Played           *PlayedData `json:"played"`
}

// PlayedData is the song counted last.
type PlayedData struct {
	Path  string `json:"path"`
	Plays int    `json:"plays"`
}

// HelloData is the result of hello.
type HelloData struct {
	Server   ServerInfo `json:"server"`
	Versions []int      `json:"versions"`
}

// ServerInfo names the server.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// PositionData is the data of a position event.
type PositionData struct {
	Track      *int    `json:"track"`
	PositionMS int64   `json:"position_ms"`
	Path       *string `json:"path"`
}

// Sources of a state.
const (
	SourceCD    = "cd"
	SourceFiles = "files"
)

// PathsArgs are the args of library.delete, playlist.add and playlist.remove.
type PathsArgs struct {
	Paths []string `json:"paths"`
}

// RenameArgs are the args of library.rename. Name is the new last part of Path.
type RenameArgs struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// FilesArgs are the args of library.files.
type FilesArgs struct {
	Folder string `json:"folder"`
	Offset int    `json:"offset"`
}

// FilesData is the result of library.files. Entries are FileData.
type FilesData struct {
	Entries []json.RawMessage `json:"entries"`
	Total   int               `json:"total"`
}

// FileData is one file or folder. Size is 0 for a folder.
type FileData struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// MoveArgs are the args of library.move. To is a folder, "" is the music folder.
type MoveArgs struct {
	Paths []string `json:"paths"`
	To    string   `json:"to"`
}

// MkdirArgs are the args of library.mkdir.
type MkdirArgs struct {
	Path string `json:"path"`
}

// ArtArgs are the args of art.search, art.preview and art.download.
type ArtArgs struct {
	Query   string `json:"query"`
	Kind    string `json:"kind"`
	Folder  string `json:"folder"`
	Release string `json:"release"`
	ID      string `json:"id"`
}

// ArtSearchData is the result of art.search.
type ArtSearchData struct {
	Releases []ArtReleaseData `json:"releases"`
}

// ArtReleaseData is one release with its pictures.
type ArtReleaseData struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Format  string         `json:"format"`
	Country string         `json:"country"`
	Date    string         `json:"date"`
	Label   string         `json:"label"`
	Images  []ArtImageData `json:"images"`
}

// ArtImageData names one picture.
type ArtImageData struct {
	ID string `json:"id"`
}

// LyricsArgs are the args of lyrics.get.
type LyricsArgs struct {
	Path string `json:"path"`
}

// LyricsShiftArgs are the args of lyrics.shift. A positive MS shows the lines later.
type LyricsShiftArgs struct {
	Path string `json:"path"`
	MS   *int   `json:"ms"`
}

// LyricsData is the result of lyrics.get and lyrics.shift. ShiftMS is already in
// the line times.
type LyricsData struct {
	Lines   []LyricLineData `json:"lines"`
	ShiftMS int64           `json:"shift_ms"`
}

// LyricLineData is one line and the position in the song at which it starts.
type LyricLineData struct {
	MS   int64  `json:"ms"`
	Text string `json:"text"`
}

// PlaylistData is the result of the playlist commands.
type PlaylistData struct {
	Paths []string `json:"paths"`
}

// MaxPaths is the most paths one command takes.
const MaxPaths = 500

// PlayFilesArgs are the args of library.play.
type PlayFilesArgs struct {
	Paths []string `json:"paths"`
	Index int      `json:"index"`
}

type reply struct {
	V      int     `json:"v"`
	ID     *string `json:"id"`
	OK     bool    `json:"ok"`
	Result any     `json:"result,omitempty"`
	Error  *Error  `json:"error,omitempty"`
}

type event struct {
	V     int    `json:"v"`
	Event string `json:"event"`
	Data  any    `json:"data"`
}

// Message is a reply or an event line as a client sees it.
type Message struct {
	V      int             `json:"v"`
	ID     *string         `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
	Event  string          `json:"event"`
	Data   json.RawMessage `json:"data"`
}

// IsEvent tells an event from a reply.
func (m Message) IsEvent() bool {
	return m.Event != ""
}

// ParseMessage reads one reply or event line.
func ParseMessage(line []byte) (Message, error) {
	var m Message
	if err := json.Unmarshal(line, &m); err != nil {
		return Message{}, fmt.Errorf("invalid message: %w", err)
	}
	if m.Event == "" && !m.OK && m.Error == nil {
		return Message{}, fmt.Errorf("invalid message: neither a reply nor an event")
	}
	return m, nil
}

// EncodeRequest encodes a request line. Nil args are left out.
func EncodeRequest(id, cmd string, args any) ([]byte, error) {
	req := struct {
		V    int    `json:"v"`
		ID   string `json:"id"`
		Cmd  string `json:"cmd"`
		Args any    `json:"args,omitempty"`
	}{V: Version, ID: id, Cmd: cmd, Args: args}
	return line(req)
}

// OKReply encodes a successful reply line. A nil result becomes an empty object.
func OKReply(id string, result any) ([]byte, error) {
	if result == nil {
		result = struct{}{}
	}
	return line(reply{V: Version, ID: &id, OK: true, Result: result})
}

// FailReply encodes a failed reply line. An empty id is sent as null.
func FailReply(id string, e *Error) ([]byte, error) {
	r := reply{V: Version, OK: false, Error: e}
	if id != "" {
		r.ID = &id
	}
	return line(r)
}

// EventLine encodes an event line.
func EventLine(name string, data any) ([]byte, error) {
	return line(event{V: Version, Event: name, Data: data})
}

func line(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
