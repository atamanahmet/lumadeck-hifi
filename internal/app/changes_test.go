package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type changeRig struct {
	*rig
	changes chan struct{}
	sub     *Subscription
}

func newChangeRig(t *testing.T, disc domain.Disc, driveErr error) *changeRig {
	t.Helper()
	c := &changeRig{
		rig:     &rig{audio: newFakeAudio(), drive: &fakeDrive{}, store: &memStore{level: 70}},
		changes: make(chan struct{}, 1),
	}
	c.drive.set(disc, driveErr)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	c.svc = New(c.audio, c.drive, c.store, Config{}, func(int) int { return 0 }, logger, WithDiscChanges(c.changes))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.svc.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	c.sub = c.svc.Subscribe()
	c.svc.SetTopics(c.sub, TopicState)
	return c
}

func (c *changeRig) waitState(t *testing.T, ok func(domain.State) bool) domain.State {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		if st := c.svc.State(); ok(st) {
			return st
		}
		select {
		case <-c.sub.Ready():
		case <-timeout:
			t.Fatalf("state never reached the wanted value, last = %+v", c.svc.State())
		}
	}
}

func TestInsertedDiscIsReadWithoutAPlayCommand(t *testing.T) {
	c := newChangeRig(t, domain.Disc{}, domain.ErrNoDisc)
	c.changes <- struct{}{}
	c.waitState(t, func(st domain.State) bool { return st.Drive == domain.DriveNoDisc })
	c.drive.set(discOf("d1", 3), nil)

	c.changes <- struct{}{}

	st := c.waitState(t, func(st domain.State) bool { return st.DiscID == "d1" })
	if st.Drive != domain.DriveReady {
		t.Errorf("drive = %v, want ready", st.Drive)
	}
	if d, ok := c.svc.Disc(); !ok || len(d.Tracks) != 3 {
		t.Errorf("Disc() = %+v, %v, want 3 tracks", d, ok)
	}
}

func TestOpenedTrayStopsPlaybackAndClearsTheDisc(t *testing.T) {
	c := newChangeRig(t, discOf("d1", 3), nil)
	c.svc.Play(0)
	c.drive.set(domain.Disc{}, domain.ErrNoDisc)

	c.changes <- struct{}{}

	st := c.waitState(t, func(st domain.State) bool { return st.Drive == domain.DriveNoDisc })
	if st.Status != domain.StatusStopped || st.DiscID != "" {
		t.Errorf("state = %+v, want stopped with no disc", st)
	}
	wantCalls(t, c.audio, "play 1", "stop")
}

func TestSwappedDiscIsReplacedWhileStopped(t *testing.T) {
	c := newChangeRig(t, discOf("d1", 3), nil)
	c.svc.Play(0)
	c.svc.Stop()
	c.drive.set(discOf("d2", 5), nil)

	c.changes <- struct{}{}

	c.waitState(t, func(st domain.State) bool { return st.DiscID == "d2" })
	if d, _ := c.svc.Disc(); len(d.Tracks) != 5 {
		t.Errorf("tracks = %d, want 5", len(d.Tracks))
	}
}
