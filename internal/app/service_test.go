package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/domain"
)

type fakeAudio struct {
	mu     sync.Mutex
	calls  []string
	err    map[string]error
	events chan AudioEvent
}

func newFakeAudio() *fakeAudio {
	return &fakeAudio{err: map[string]error{}, events: make(chan AudioEvent, 8)}
}

func (f *fakeAudio) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	return f.err[call[:max(0, indexOf(call, ' '))]]
}

func indexOf(s string, c byte) int {
	for i := range len(s) {
		if s[i] == c {
			return i
		}
	}
	return len(s)
}

func (f *fakeAudio) PlayTrack(_ context.Context, t int) error {
	return f.record(fmt.Sprintf("play %d", t))
}
func (f *fakeAudio) PlayFile(_ context.Context, path string) error {
	return f.record("file " + path)
}
func (f *fakeAudio) Pause(context.Context) error               { return f.record("pause") }
func (f *fakeAudio) Resume(context.Context) error              { return f.record("resume") }
func (f *fakeAudio) Stop(context.Context) error                { return f.record("stop") }
func (f *fakeAudio) Seek(context.Context, time.Duration) error { return nil }
func (f *fakeAudio) SetVolume(_ context.Context, l int) error {
	return f.record(fmt.Sprintf("volume %d", l))
}
func (f *fakeAudio) Renamed(path string)       { f.record("renamed " + path) }
func (f *fakeAudio) Events() <-chan AudioEvent { return f.events }

func (f *fakeAudio) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

type fakeDrive struct {
	mu     sync.Mutex
	disc   domain.Disc
	err    error
	ejects int
	reads  int
}

func (f *fakeDrive) Disc(context.Context) (domain.Disc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return f.disc, f.err
}

func (f *fakeDrive) Eject(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ejects++
	return f.err
}

func (f *fakeDrive) set(d domain.Disc, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disc, f.err = d, err
}

type memStore struct {
	level int
	saved []int
}

func (m *memStore) Load() (int, int) { return m.level, domain.MaxVolume }
func (m *memStore) Save(l int, _ int) error {
	m.saved = append(m.saved, l)
	return nil
}

func discOf(id string, n int) domain.Disc {
	d := domain.Disc{ID: id}
	for i := 1; i <= n; i++ {
		d.Tracks = append(d.Tracks, domain.Track{Number: i, Length: 100 * time.Second})
	}
	return d
}

type rig struct {
	svc   *Service
	audio *fakeAudio
	drive *fakeDrive
	store *memStore
}

func newRig(disc domain.Disc, driveErr error) *rig {
	r := &rig{audio: newFakeAudio(), drive: &fakeDrive{}, store: &memStore{level: 70}}
	r.drive.set(disc, driveErr)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r.svc = New(r.audio, r.drive, r.store, Config{}, func(int) int { return 0 }, logger)
	return r
}

func wantCalls(t *testing.T, a *fakeAudio, want ...string) {
	t.Helper()
	if got := a.log(); !slices.Equal(got, want) {
		t.Errorf("audio calls = %v, want %v", got, want)
	}
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s error = %v, want %v", what, got, want)
	}
}

func TestPlayReadsTheDiscThenStartsTrackOne(t *testing.T) {
	r := newRig(discOf("a", 3), nil)

	st, err := r.svc.Play(0)

	if err != nil {
		t.Fatalf("Play error = %v, want nil", err)
	}
	if st.Status != domain.StatusLoading || st.Track != 1 || st.DiscID != "a" {
		t.Errorf("state = %+v, want loading track 1 of disc a", st)
	}
	wantCalls(t, r.audio, "play 1")
}

func TestStartedEventMovesLoadingToPlaying(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(2)

	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 2})

	if got := r.svc.State().Status; got != domain.StatusPlaying {
		t.Errorf("status = %v, want playing", got)
	}
}

func TestStartedEventForAnotherTrackIsIgnored(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(2)

	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 3})

	if got := r.svc.State().Status; got != domain.StatusLoading {
		t.Errorf("status = %v, want loading", got)
	}
}

func TestPlayWithoutDiscFailsAndTouchesNoAudio(t *testing.T) {
	r := newRig(domain.Disc{}, domain.ErrNoDisc)

	_, err := r.svc.Play(0)

	wantErr(t, "Play", err, domain.ErrNoDisc)
	wantCalls(t, r.audio)
}

func TestPlayReportsDriveNotAnswering(t *testing.T) {
	r := newRig(domain.Disc{}, fmt.Errorf("toc: %w", domain.ErrDriveNotAnswering))

	_, err := r.svc.Play(0)

	wantErr(t, "Play", err, domain.ErrDriveNotAnswering)
	if got := r.svc.State().Drive; got != domain.DriveNotAnswering {
		t.Errorf("drive = %v, want not_answering", got)
	}
}

func TestPlayOpensTheDriveAgainAfterItWasLost(t *testing.T) {
	r := newRig(domain.Disc{}, domain.ErrDriveLost)
	_, err := r.svc.Play(0)
	wantErr(t, "first Play", err, domain.ErrDriveLost)

	r.drive.set(discOf("a", 3), nil)
	_, err = r.svc.Play(0)

	if err != nil {
		t.Fatalf("Play after replug error = %v, want nil", err)
	}
	wantCalls(t, r.audio, "play 1")
}

func TestAudioFailureStopsReleasesAndReportsDriveLost(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(2)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 2})

	r.svc.onAudio(AudioEvent{Kind: AudioFailed})

	st := r.svc.State()
	if st.Status != domain.StatusStopped || st.Drive != domain.DriveLost {
		t.Errorf("state = %v %v, want stopped and lost", st.Status, st.Drive)
	}
	wantErr(t, "state", st.Err, domain.ErrDriveLost)
	wantCalls(t, r.audio, "play 2", "stop")
}

func TestPlayAfterAudioFailureReadsTheDiscAgain(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(2)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 2})
	r.svc.onAudio(AudioEvent{Kind: AudioFailed})
	reads := r.drive.reads

	_, err := r.svc.Play(0)

	if err != nil {
		t.Fatalf("Play error = %v, want nil", err)
	}
	if r.drive.reads != reads+1 {
		t.Errorf("disc reads = %d, want %d", r.drive.reads, reads+1)
	}
	if st := r.svc.State(); st.Drive != domain.DriveReady || st.Err != nil {
		t.Errorf("state = drive %v error %v, want ready and no error", st.Drive, st.Err)
	}
}

func TestEndOfLastTrackStopsWithoutError(t *testing.T) {
	r := newRig(discOf("a", 2), nil)
	r.svc.Play(2)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 2})

	r.svc.onAudio(AudioEvent{Kind: AudioEnded})

	st := r.svc.State()
	if st.Status != domain.StatusStopped || st.Err != nil || st.Drive != domain.DriveReady {
		t.Errorf("state = %v %v %v, want stopped, no error, ready", st.Status, st.Err, st.Drive)
	}
}

func TestEarlyEndOfFileCountsAsDriveLost(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})

	r.svc.onAudio(AudioEvent{Kind: AudioEnded})

	if got := r.svc.State().Drive; got != domain.DriveLost {
		t.Errorf("drive = %v, want lost", got)
	}
}

func TestAudioTimeoutMeansDriveNotAnswering(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.audio.err["play"] = fmt.Errorf("mpv: %w", context.DeadlineExceeded)

	r.svc.Play(1)

	st := r.svc.State()
	if st.Drive != domain.DriveNotAnswering || st.Status != domain.StatusStopped {
		t.Errorf("state = %v %v, want not_answering and stopped", st.Drive, st.Status)
	}
	wantErr(t, "state", st.Err, domain.ErrDriveNotAnswering)
}

func TestAudioProcessDeathReportsPlayerUnavailable(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})

	r.svc.onAudio(AudioEvent{Kind: AudioDied})

	st := r.svc.State()
	if st.Status != domain.StatusStopped {
		t.Errorf("status = %v, want stopped", st.Status)
	}
	wantErr(t, "state", st.Err, domain.ErrPlayerUnavailable)
}

func TestPauseWhileLoadingPausesTheAudioAfterItStarts(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	r.svc.Pause()
	wantCalls(t, r.audio, "play 1")

	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})

	wantCalls(t, r.audio, "play 1", "pause")
	if got := r.svc.State().Status; got != domain.StatusPaused {
		t.Errorf("status = %v, want paused", got)
	}
}

func TestPauseAndResumeDoNotReadTheDiscAgain(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})
	reads := r.drive.reads

	r.svc.Pause()
	r.svc.Play(0)

	wantCalls(t, r.audio, "play 1", "pause", "resume")
	if r.drive.reads != reads {
		t.Errorf("disc reads = %d, want %d", r.drive.reads, reads)
	}
}

func TestVolumeStartsFromTheStoreAndIsSaved(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	if got := r.svc.State().Volume; got != 70 {
		t.Errorf("start volume = %d, want 70", got)
	}

	r.svc.SetVolume(35)

	wantCalls(t, r.audio, "volume 35")
	if !slices.Equal(r.store.saved, []int{35}) {
		t.Errorf("saved = %v, want [35]", r.store.saved)
	}
}

func TestEjectStopsThenEjectsAndClearsTheDisc(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})

	_, err := r.svc.Eject()

	if err != nil {
		t.Fatalf("Eject error = %v, want nil", err)
	}
	wantCalls(t, r.audio, "play 1", "stop")
	if r.drive.ejects != 1 {
		t.Errorf("ejects = %d, want 1", r.drive.ejects)
	}
	st := r.svc.State()
	if st.Drive != domain.DriveNoDisc || st.DiscID != "" || st.Status != domain.StatusStopped {
		t.Errorf("state = %+v, want stopped with no disc", st)
	}
}

func TestPositionIsRelativeToTheCurrentTrack(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(2)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 2})
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, AllTopics)
	sub.Take()

	r.svc.onAudio(AudioEvent{Kind: AudioPosition, Position: 130 * time.Second})

	u := sub.Take()
	if u.Position == nil || u.Position.Track != 2 || u.Position.Position != 30*time.Second {
		t.Errorf("position update = %+v, want track 2 at 30s", u.Position)
	}
	if got := r.svc.State().Position; got != 30*time.Second {
		t.Errorf("state position = %v, want 30s", got)
	}
}

func TestSubscriberGetsTheCurrentStateAndDiscWhenItSubscribes(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	sub := r.svc.Subscribe()

	r.svc.SetTopics(sub, TopicState|TopicDisc)

	u := sub.Take()
	if u.State == nil || u.State.DiscID != "a" {
		t.Errorf("state update = %+v, want disc a", u.State)
	}
	if !u.DiscChanged || u.Disc == nil || u.Disc.ID != "a" {
		t.Errorf("disc update = %v %+v, want disc a", u.DiscChanged, u.Disc)
	}
	select {
	case <-sub.Ready():
	default:
		t.Error("Ready had no signal after SetTopics")
	}
}

func TestSlowSubscriberKeepsOnlyTheNewestState(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, TopicState)
	sub.Take()

	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})
	r.svc.Pause()

	u := sub.Take()
	if u.State == nil || u.State.Status != domain.StatusPaused {
		t.Errorf("state update = %+v, want paused", u.State)
	}
	if again := sub.Take(); again.State != nil {
		t.Errorf("second Take = %+v, want nothing", again.State)
	}
}

func TestNewStateDropsTheUnsentPositionOfThePreviousSong(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, AllTopics)
	sub.Take()

	r.svc.onAudio(AudioEvent{Kind: AudioPosition, Position: 50 * time.Second})
	r.svc.Play(2)

	u := sub.Take()
	if u.State == nil || u.Position != nil {
		t.Errorf("update = %+v %+v, want a state and no position", u.State, u.Position)
	}
}

func TestLengthOfThePlayingFileComesFromTheAudioPlayer(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.PlayFiles([]string{"a.mp3", "b.mp3"}, 0)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Path: "a.mp3"})
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, TopicState)
	sub.Take()

	r.svc.onAudio(AudioEvent{Kind: AudioLength, Path: "other.mp3", Length: time.Second})
	r.svc.onAudio(AudioEvent{Kind: AudioLength, Path: "a.mp3", Length: 3 * time.Minute})

	if u := sub.Take(); u.State == nil || u.State.Length != 3*time.Minute {
		t.Errorf("state update = %+v, want length 3m", u.State)
	}
	r.svc.Next()
	if got := r.svc.State().Length; got != 0 {
		t.Errorf("length of the next file = %v, want unknown", got)
	}
}

func TestSubscriberOnlyGetsItsTopics(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, TopicDisc)
	sub.Take()

	r.svc.Play(1)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 1})
	r.svc.onAudio(AudioEvent{Kind: AudioPosition, Position: time.Second})

	u := sub.Take()
	if u.State != nil || u.Position != nil {
		t.Errorf("update = %+v %+v, want no state or position", u.State, u.Position)
	}
}

func TestUnsubscribedSubscriberGetsNothing(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	sub := r.svc.Subscribe()
	r.svc.SetTopics(sub, TopicState)
	sub.Take()
	r.svc.Unsubscribe(sub)

	r.svc.Play(1)

	if u := sub.Take(); u.State != nil {
		t.Errorf("update = %+v, want nothing", u.State)
	}
}

func TestShuffleReplacesTheNextTrackThePlayerStartsByItself(t *testing.T) {
	r := newRig(discOf("a", 3), nil)
	r.svc.Play(2)
	r.svc.onAudio(AudioEvent{Kind: AudioStarted, Track: 2})
	r.svc.SetShuffle(true)

	r.svc.onAudio(AudioEvent{Kind: AudioTrackChanged, Track: 3})

	wantCalls(t, r.audio, "play 2", "play 1")
	if st := r.svc.State(); st.Status != domain.StatusLoading || st.Track != 1 {
		t.Errorf("state = %v track %d, want loading track 1", st.Status, st.Track)
	}
}

type deadlineAudio struct {
	*fakeAudio
	left time.Duration
}

func (d *deadlineAudio) PlayTrack(ctx context.Context, track int) error {
	if dl, ok := ctx.Deadline(); ok {
		d.left = time.Until(dl)
	}
	return d.fakeAudio.PlayTrack(ctx, track)
}

func TestPlayGetsALongerTimeThanOtherAudioCommands(t *testing.T) {
	audio := &deadlineAudio{fakeAudio: newFakeAudio()}
	drive := &fakeDrive{}
	drive.set(discOf("a", 2), nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(audio, drive, &memStore{level: 70}, Config{CommandTimeout: time.Second, PlayTimeout: time.Minute}, nil, logger)

	svc.Play(0)

	if audio.left < 30*time.Second {
		t.Errorf("time left for PlayTrack = %v, want about a minute, not the command timeout", audio.left)
	}
}
