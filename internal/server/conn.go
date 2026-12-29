package server

import (
	"bufio"
	"context"
	"errors"
	"net"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/app"
	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

func (s *Server) serveConn(ctx context.Context, c net.Conn) {
	cctx, cancel := context.WithCancel(ctx)
	sub := s.be.Subscribe()
	replies := make(chan []byte, 16)
	done := make(chan struct{})
	go func() {
		<-cctx.Done()
		c.Close()
	}()
	go func() {
		defer close(done)
		s.writeLoop(cctx, c, sub, replies)
		cancel()
	}()
	s.readLoop(cctx, c, sub, replies)
	close(replies)
	<-done
	cancel()
	s.be.Unsubscribe(sub)
}

func (s *Server) readLoop(ctx context.Context, c net.Conn, sub *app.Subscription, replies chan<- []byte) {
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, min(4096, s.opt.MaxLine)), s.opt.MaxLine)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		reply, after := s.dispatch(line, sub)
		select {
		case replies <- reply:
		case <-ctx.Done():
			return
		}
		if after != nil {
			after()
		}
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		b, _ := protocol.FailReply("", &protocol.Error{Code: protocol.CodeBadRequest, Message: "line too long"})
		select {
		case replies <- b:
		case <-ctx.Done():
		}
	}
}

func (s *Server) writeLoop(ctx context.Context, c net.Conn, sub *app.Subscription, replies <-chan []byte) {
	write := func(b []byte) bool {
		c.SetWriteDeadline(time.Now().Add(s.opt.WriteTimeout))
		_, err := c.Write(b)
		return err == nil
	}
	flushReplies := func() (open, ok bool) {
		for {
			select {
			case r, more := <-replies:
				if !more {
					return false, true
				}
				if !write(r) {
					return true, false
				}
			default:
				return true, true
			}
		}
	}
	for {
		open, ok := flushReplies()
		if !ok || !open {
			return
		}
		select {
		case <-ctx.Done():
			return
		case r, more := <-replies:
			if !more || !write(r) {
				return
			}
		case <-sub.Ready():
			open, ok := flushReplies()
			if !ok {
				return
			}
			if !s.writeUpdate(write, sub.Take()) || !open {
				return
			}
		}
	}
}

func (s *Server) writeUpdate(write func([]byte) bool, u app.Update) bool {
	lines := make([][]byte, 0, 4)
	if u.State != nil {
		if b, err := protocol.EventLine(protocol.TopicState, stateData(*u.State)); err == nil {
			lines = append(lines, b)
		}
	}
	if u.DiscChanged {
		if b, err := protocol.EventLine(protocol.TopicDisc, discData(u.Disc)); err == nil {
			lines = append(lines, b)
		}
	}
	if u.Library != nil {
		if b, err := protocol.EventLine(protocol.TopicLibrary, protocol.LibraryData{Revision: *u.Library}); err == nil {
			lines = append(lines, b)
		}
	}
	if u.Position != nil {
		d := protocol.PositionData{Track: optional(u.Position.Track), Path: optional(u.Position.Path), PositionMS: u.Position.Position.Milliseconds()}
		if b, err := protocol.EventLine(protocol.TopicPosition, d); err == nil {
			lines = append(lines, b)
		}
	}
	for _, b := range lines {
		if !write(b) {
			return false
		}
	}
	return true
}
