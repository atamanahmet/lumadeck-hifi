package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

func renderState(w io.Writer, raw json.RawMessage) error {
	var s protocol.StateData
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("unexpected state: %w", err)
	}
	track := "-"
	if s.Track != nil {
		track = fmt.Sprint(*s.Track)
	}
	disc := "-"
	if s.DiscID != nil {
		disc = *s.DiscID
	}
	problem := "-"
	if s.Error != nil {
		problem = s.Error.Code + ": " + s.Error.Message
	}
	fmt.Fprintf(w, "status    %s\n", s.Status)
	if s.Path != nil {
		fmt.Fprintf(w, "file      %s\n", *s.Path)
	}
	fmt.Fprintf(w, "track     %s\n", track)
	fmt.Fprintf(w, "position  %s\n", clock(s.PositionMS))
	fmt.Fprintf(w, "volume    %d\n", s.Volume)
	fmt.Fprintf(w, "shuffle   %s\n", onOff(s.Shuffle))
	fmt.Fprintf(w, "drive     %s\n", s.Drive)
	fmt.Fprintf(w, "disc      %s\n", disc)
	_, err := fmt.Fprintf(w, "error     %s\n", problem)
	return err
}

func renderDisc(w io.Writer, raw json.RawMessage) error {
	var d protocol.DiscData
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("unexpected disc: %w", err)
	}
	id := "-"
	if d.DiscID != nil {
		id = *d.DiscID
	}
	fmt.Fprintf(w, "disc      %s\n", id)
	if d.Album != nil {
		fmt.Fprintf(w, "album     %s, %s\n", d.Album.Title, d.Album.Artist)
	}
	if d.HasCover {
		fmt.Fprintln(w, "cover     yes")
	}
	fmt.Fprintf(w, "metadata  %s\n", d.Metadata)
	for _, t := range d.Tracks {
		fmt.Fprintf(w, "%3d  %s  %s\n", t.Number, clock(t.LengthMS), t.Title)
	}
	for _, c := range d.Candidates {
		fmt.Fprintf(w, "release   %s  %s, %s\n", c.Release, c.Title, c.Artist)
	}
	return nil
}

func renderMessage(text string) func(io.Writer, json.RawMessage) error {
	return func(w io.Writer, _ json.RawMessage) error {
		_, err := fmt.Fprintln(w, text)
		return err
	}
}

func renderEvent(w io.Writer, m protocol.Message) error {
	switch m.Event {
	case protocol.TopicState:
		var s protocol.StateData
		if err := json.Unmarshal(m.Data, &s); err != nil {
			return err
		}
		track := "-"
		if s.Track != nil {
			track = fmt.Sprint(*s.Track)
		}
		line := fmt.Sprintf("state     %s track %s volume %d shuffle %s drive %s", s.Status, track, s.Volume, onOff(s.Shuffle), s.Drive)
		if s.Error != nil {
			line += " error " + s.Error.Code
		}
		_, err := fmt.Fprintln(w, line)
		return err
	case protocol.TopicPosition:
		var p protocol.PositionData
		if err := json.Unmarshal(m.Data, &p); err != nil {
			return err
		}
		what := ""
		if p.Track != nil {
			what = fmt.Sprintf("track %d", *p.Track)
		}
		if p.Path != nil {
			what = *p.Path
		}
		_, err := fmt.Fprintf(w, "position  %s %s\n", what, clock(p.PositionMS))
		return err
	case protocol.TopicDisc:
		var d protocol.DiscData
		if err := json.Unmarshal(m.Data, &d); err != nil {
			return err
		}
		if d.DiscID == nil {
			_, err := fmt.Fprintln(w, "disc      none")
			return err
		}
		_, err := fmt.Fprintf(w, "disc      %s, %d tracks, metadata %s\n", *d.DiscID, len(d.Tracks), d.Metadata)
		return err
	case protocol.TopicLibrary:
		var l protocol.LibraryData
		if err := json.Unmarshal(m.Data, &l); err != nil {
			return err
		}
		line := fmt.Sprintf("library   revision %d playlist %d", l.Revision, l.PlaylistRevision)
		if l.Played != nil {
			line += fmt.Sprintf(" played %s %d", l.Played.Path, l.Played.Plays)
		}
		_, err := fmt.Fprintln(w, line)
		return err
	}
	_, err := fmt.Fprintf(w, "%s\n", m.Event)
	return err
}

func clock(ms int64) string {
	s := ms / 1000
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
