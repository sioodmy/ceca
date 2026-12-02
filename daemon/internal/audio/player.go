package audio

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/ceca/daemon/internal/config"
	"github.com/ceca/daemon/internal/db"
)

type RepeatMode string

const (
	RepeatOff RepeatMode = "off"
	RepeatAll RepeatMode = "all"
	RepeatOne RepeatMode = "one"
)

type PlaybackState struct {
	CurrentTrack    *db.Track  `json:"current_track"`
	Queue           []db.Track `json:"queue"`
	CurrentIndex    int        `json:"current_index"`
	IsPlaying       bool       `json:"is_playing"`
	PositionMs      int64      `json:"position_ms"`
	DurationMs      int64      `json:"duration_ms"`
	Volume          float64    `json:"volume"`
	Muted           bool       `json:"muted"`
	Shuffle         bool       `json:"shuffle"`
	Repeat          RepeatMode `json:"repeat"`
	HasNext         bool       `json:"has_next"`
	HasPrevious     bool       `json:"has_previous"`
	PlaybackVersion int64      `json:"playback_version"`
}

type savedPlaybackState struct {
	AlbumID    int64      `json:"album_id"`
	TrackID    int64      `json:"track_id"`
	PositionMs int64      `json:"position_ms"`
	Volume     float64    `json:"volume"`
	Shuffle    bool       `json:"shuffle"`
	Repeat     RepeatMode `json:"repeat"`
}

type Event struct {
	Type     string        `json:"type"` // "state" | "position" | "seeked"
	State    PlaybackState `json:"state"`
	SeekedMs int64         `json:"seeked_ms,omitempty"`
}

type Player struct {
	mu                sync.Mutex
	libraryDir        string
	mpvCmd            *exec.Cmd
	mpvSockPath       string
	mpvConn           net.Conn
	mpvWriteMu        sync.Mutex
	reqID             int64
	loadingTrack      bool
	pendingStartPosMs int64

	// Queue state
	originalQueue []db.Track
	queue         []db.Track
	currentIndex  int
	isPlaying     bool
	positionMs    int64
	durationMs    int64
	volume        float64
	muted         bool
	shuffle       bool
	repeat        RepeatMode
	version       int64

	// Subscribers
	subMu       sync.RWMutex
	subscribers map[chan Event]struct{}

	stopCh       chan struct{}
	lastSavedPos int64
	lastSaveTime time.Time
}

func NewPlayer(libraryDir string) (*Player, error) {
	p := &Player{
		libraryDir:   libraryDir,
		currentIndex: -1,
		volume:       85,
		repeat:       RepeatOff,
		subscribers:  make(map[chan Event]struct{}),
		stopCh:       make(chan struct{}),
	}

	if err := p.startMPV(); err != nil {
		return nil, err
	}

	go p.readLoop()
	go p.persistLoop()

	return p, nil
}

func (p *Player) SetLibraryDir(dir string) {
	p.mu.Lock()
	p.libraryDir = dir
	p.mu.Unlock()
}

func (p *Player) startMPV() error {
	if err := os.MkdirAll(config.RuntimeDir(), 0o700); err != nil {
		return err
	}
	sockPath := filepath.Join(config.RuntimeDir(), fmt.Sprintf("mpv-%d.sock", os.Getpid()))
	_ = os.Remove(sockPath)
	p.mpvSockPath = sockPath

	mpvBin := os.Getenv("CECA_MPV")
	if mpvBin == "" {
		mpvBin = "mpv"
	}

	cmd := exec.Command(
		mpvBin,
		"--idle=yes",
		"--no-video",
		"--no-terminal",
		"--audio-display=no",
		"--gapless-audio=yes",
		"--audio-client-name=Ceca",
		"--keep-open=no",
		"--input-ipc-server="+sockPath,
	)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start mpv backend: %w", err)
	}
	p.mpvCmd = cmd

	// Wait for mpv IPC socket
	var conn net.Conn
	var dialErr error
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, dialErr = net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if dialErr == nil {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if conn == nil {
		_ = cmd.Process.Kill()
		return fmt.Errorf("connect to mpv ipc socket: %w", dialErr)
	}
	p.mpvConn = conn

	// Observe properties for real-time updates
	_ = p.sendMPV("observe_property", 1, "pause")
	_ = p.sendMPV("observe_property", 2, "time-pos")
	_ = p.sendMPV("observe_property", 3, "duration")
	_ = p.sendMPV("observe_property", 4, "volume")
	_ = p.sendMPV("observe_property", 5, "mute")
	_ = p.sendMPV("set_property", "volume", p.volume)

	return nil
}

func (p *Player) Close() {
	select {
	case <-p.stopCh:
	default:
		close(p.stopCh)
	}
	p.saveStateNow()
	_ = p.sendMPV("quit")
	if p.mpvConn != nil {
		_ = p.mpvConn.Close()
	}
	if p.mpvCmd != nil && p.mpvCmd.Process != nil {
		done := make(chan error, 1)
		go func() { done <- p.mpvCmd.Wait() }()
		select {
		case <-done:
		case <-time.After(1200 * time.Millisecond):
			_ = p.mpvCmd.Process.Kill()
		}
	}
	if p.mpvSockPath != "" {
		_ = os.Remove(p.mpvSockPath)
	}
}

func (p *Player) Subscribe() chan Event {
	ch := make(chan Event, 16)
	p.subMu.Lock()
	p.subscribers[ch] = struct{}{}
	p.subMu.Unlock()
	ch <- Event{Type: "state", State: p.State()}
	return ch
}

func (p *Player) Unsubscribe(ch chan Event) {
	p.subMu.Lock()
	delete(p.subscribers, ch)
	p.subMu.Unlock()
	close(ch)
}

func (p *Player) emit(eventType string, seekedMs int64) {
	ev := Event{
		Type:     eventType,
		State:    p.State(),
		SeekedMs: seekedMs,
	}
	p.subMu.RLock()
	for ch := range p.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop stale position ticks if consumer is momentarily slow
		}
	}
	p.subMu.RUnlock()
}

func (p *Player) State() PlaybackState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stateLocked()
}

func (p *Player) stateLocked() PlaybackState {
	var cur *db.Track
	if p.currentIndex >= 0 && p.currentIndex < len(p.queue) {
		t := p.queue[p.currentIndex]
		cur = &t
	}
	queueCopy := make([]db.Track, len(p.queue))
	copy(queueCopy, p.queue)

	hasNext := false
	hasPrev := false
	if len(p.queue) > 0 && p.currentIndex >= 0 {
		hasNext = p.currentIndex < len(p.queue)-1 || p.repeat == RepeatAll
		hasPrev = p.currentIndex > 0 || p.repeat == RepeatAll || p.positionMs > 3000
	}

	dur := p.durationMs
	if dur <= 0 && cur != nil && cur.DurationSecs != nil {
		dur = int64(math.Round(*cur.DurationSecs * 1000.0))
	}

	return PlaybackState{
		CurrentTrack:    cur,
		Queue:           queueCopy,
		CurrentIndex:    p.currentIndex,
		IsPlaying:       p.isPlaying,
		PositionMs:      p.positionMs,
		DurationMs:      dur,
		Volume:          p.volume,
		Muted:           p.muted,
		Shuffle:         p.shuffle,
		Repeat:          p.repeat,
		HasNext:         hasNext,
		HasPrevious:     hasPrev,
		PlaybackVersion: p.version,
	}
}

func (p *Player) sendMPV(args ...any) error {
	p.mpvWriteMu.Lock()
	defer p.mpvWriteMu.Unlock()
	if p.mpvConn == nil {
		return errors.New("mpv not connected")
	}
	p.reqID++
	payload := map[string]any{
		"command":    args,
		"request_id": p.reqID,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = p.mpvConn.Write(data)
	return err
}

func (p *Player) readLoop() {
	scanner := bufio.NewScanner(p.mpvConn)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	var lastPosEmit time.Time

	for scanner.Scan() {
		var msg map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		eventName, _ := msg["event"].(string)
		if eventName == "" {
			continue
		}

		switch eventName {
		case "property-change":
			name, _ := msg["name"].(string)
			data := msg["data"]
			switch name {
			case "pause":
				if paused, ok := data.(bool); ok {
					p.mu.Lock()
					playing := !paused && p.currentIndex >= 0
					changed := p.isPlaying != playing
					p.isPlaying = playing
					if changed {
						p.version++
					}
					p.mu.Unlock()
					if changed {
						p.emit("state", 0)
					}
				}
			case "time-pos":
				if secs, ok := data.(float64); ok && secs >= 0 {
					ms := int64(math.Round(secs * 1000.0))
					p.mu.Lock()
					p.positionMs = ms
					p.mu.Unlock()
					if time.Since(lastPosEmit) >= 120*time.Millisecond {
						lastPosEmit = time.Now()
						p.emit("position", 0)
					}
				}
			case "duration":
				if secs, ok := data.(float64); ok && secs > 0 {
					ms := int64(math.Round(secs * 1000.0))
					p.mu.Lock()
					changed := p.durationMs != ms
					p.durationMs = ms
					p.mu.Unlock()
					if changed {
						p.emit("state", 0)
					}
				}
			case "volume":
				if vol, ok := data.(float64); ok {
					p.mu.Lock()
					changed := math.Abs(p.volume-vol) >= 0.5
					p.volume = math.Round(vol)
					p.mu.Unlock()
					if changed {
						p.emit("state", 0)
					}
				}
			case "mute":
				if muted, ok := data.(bool); ok {
					p.mu.Lock()
					changed := p.muted != muted
					p.muted = muted
					p.mu.Unlock()
					if changed {
						p.emit("state", 0)
					}
				}
			}

		case "file-loaded":
			p.mu.Lock()
			p.loadingTrack = false
			seekStart := p.pendingStartPosMs
			p.pendingStartPosMs = 0
			p.mu.Unlock()
			if seekStart > 0 {
				_ = p.sendMPV("seek", float64(seekStart)/1000.0, "absolute")
			}
			p.emit("state", 0)

		case "end-file":
			reason, _ := msg["reason"].(string)
			if reason == "eof" {
				p.handleTrackEOF()
			}
		}
	}
}

func (p *Player) handleTrackEOF() {
	p.mu.Lock()
	if p.loadingTrack || len(p.queue) == 0 || p.currentIndex < 0 {
		p.mu.Unlock()
		return
	}
	if p.repeat == RepeatOne {
		idx := p.currentIndex
		p.mu.Unlock()
		_ = p.loadTrackAtIndex(idx, true, 0)
		return
	}
	nextIdx := p.currentIndex + 1
	if nextIdx >= len(p.queue) {
		if p.repeat == RepeatAll {
			nextIdx = 0
		} else {
			p.isPlaying = false
			p.positionMs = 0
			p.version++
			p.mu.Unlock()
			p.emit("state", 0)
			return
		}
	}
	p.mu.Unlock()
	_ = p.loadTrackAtIndex(nextIdx, true, 0)
}

func (p *Player) PlayTracks(tracks []db.Track, startIndex int, shuffle bool) error {
	if len(tracks) == 0 {
		return errors.New("empty track list")
	}
	if startIndex < 0 || startIndex >= len(tracks) {
		startIndex = 0
	}

	p.mu.Lock()
	p.originalQueue = make([]db.Track, len(tracks))
	copy(p.originalQueue, tracks)
	p.shuffle = shuffle

	if shuffle {
		p.queue = buildShuffledQueue(tracks, startIndex)
		p.currentIndex = 0
	} else {
		p.queue = make([]db.Track, len(tracks))
		copy(p.queue, tracks)
		p.currentIndex = startIndex
	}
	idx := p.currentIndex
	p.mu.Unlock()

	return p.loadTrackAtIndex(idx, true, 0)
}

func (p *Player) JumpToQueueIndex(index int) error {
	p.mu.Lock()
	if index < 0 || index >= len(p.queue) {
		p.mu.Unlock()
		return errors.New("queue index out of range")
	}
	p.mu.Unlock()
	return p.loadTrackAtIndex(index, true, 0)
}

func (p *Player) EnqueueNext(track db.Track) {
	p.mu.Lock()
	if len(p.queue) == 0 || p.currentIndex < 0 {
		p.originalQueue = []db.Track{track}
		p.queue = []db.Track{track}
		p.currentIndex = 0
		p.mu.Unlock()
		_ = p.loadTrackAtIndex(0, true, 0)
		return
	}
	insertAt := p.currentIndex + 1
	p.queue = append(p.queue[:insertAt], append([]db.Track{track}, p.queue[insertAt:]...)...)
	p.originalQueue = append(p.originalQueue, track)
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
}

func (p *Player) AddToQueue(track db.Track) {
	p.mu.Lock()
	if len(p.queue) == 0 || p.currentIndex < 0 {
		p.originalQueue = []db.Track{track}
		p.queue = []db.Track{track}
		p.currentIndex = 0
		p.mu.Unlock()
		_ = p.loadTrackAtIndex(0, true, 0)
		return
	}
	p.queue = append(p.queue, track)
	p.originalQueue = append(p.originalQueue, track)
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
}

func (p *Player) RemoveFromQueue(index int) {
	p.mu.Lock()
	if index < 0 || index >= len(p.queue) {
		p.mu.Unlock()
		return
	}
	removingCurrent := index == p.currentIndex
	p.queue = append(p.queue[:index], p.queue[index+1:]...)
	if len(p.queue) == 0 {
		p.currentIndex = -1
		p.isPlaying = false
		p.positionMs = 0
		p.durationMs = 0
		p.version++
		p.mu.Unlock()
		_ = p.sendMPV("stop")
		p.emit("state", 0)
		return
	}
	if index < p.currentIndex {
		p.currentIndex--
		p.version++
		p.mu.Unlock()
		p.emit("state", 0)
		return
	}
	if removingCurrent {
		if p.currentIndex >= len(p.queue) {
			p.currentIndex = len(p.queue) - 1
		}
		nextIdx := p.currentIndex
		wasPlaying := p.isPlaying
		p.mu.Unlock()
		_ = p.loadTrackAtIndex(nextIdx, wasPlaying, 0)
		return
	}
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
}

func (p *Player) loadTrackAtIndex(index int, autoPlay bool, startPosMs int64) error {
	p.mu.Lock()
	if index < 0 || index >= len(p.queue) {
		p.mu.Unlock()
		return errors.New("invalid queue index")
	}
	track := p.queue[index]
	fullPath := filepath.Join(p.libraryDir, filepath.FromSlash(track.FilePath))
	p.currentIndex = index
	p.positionMs = startPosMs
	if track.DurationSecs != nil {
		p.durationMs = int64(math.Round(*track.DurationSecs * 1000.0))
	} else {
		p.durationMs = 0
	}
	p.isPlaying = autoPlay
	p.loadingTrack = true
	p.pendingStartPosMs = startPosMs
	p.version++
	p.mu.Unlock()

	if _, err := os.Stat(fullPath); err != nil {
		p.mu.Lock()
		p.loadingTrack = false
		p.pendingStartPosMs = 0
		p.isPlaying = false
		p.mu.Unlock()
		p.emit("state", 0)
		return fmt.Errorf("track file missing: %w", err)
	}

	_ = p.sendMPV("set_property", "pause", !autoPlay)
	_ = p.sendMPV("loadfile", fullPath, "replace")

	p.emit("state", 0)
	p.saveStateNow()
	return nil
}

func (p *Player) Play() error {
	p.mu.Lock()
	hasTrack := p.currentIndex >= 0 && p.currentIndex < len(p.queue)
	p.mu.Unlock()
	if !hasTrack {
		return nil
	}
	if err := p.sendMPV("set_property", "pause", false); err != nil {
		return err
	}
	p.mu.Lock()
	p.isPlaying = true
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
	return nil
}

func (p *Player) Pause() error {
	if err := p.sendMPV("set_property", "pause", true); err != nil {
		return err
	}
	p.mu.Lock()
	p.isPlaying = false
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
	p.saveStateNow()
	return nil
}

func (p *Player) TogglePlayPause() error {
	p.mu.Lock()
	playing := p.isPlaying
	p.mu.Unlock()
	if playing {
		return p.Pause()
	}
	return p.Play()
}

func (p *Player) Stop() error {
	_ = p.sendMPV("stop")
	p.mu.Lock()
	p.isPlaying = false
	p.positionMs = 0
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
	return nil
}

func (p *Player) Next() error {
	p.mu.Lock()
	if len(p.queue) == 0 || p.currentIndex < 0 {
		p.mu.Unlock()
		return nil
	}
	nextIdx := p.currentIndex + 1
	if nextIdx >= len(p.queue) {
		if p.repeat == RepeatAll {
			nextIdx = 0
		} else {
			p.mu.Unlock()
			return nil
		}
	}
	p.mu.Unlock()
	return p.loadTrackAtIndex(nextIdx, true, 0)
}

func (p *Player) Previous() error {
	p.mu.Lock()
	if len(p.queue) == 0 || p.currentIndex < 0 {
		p.mu.Unlock()
		return nil
	}
	// If more than 3 seconds into track, restart track from 0 (matches Android ExoPlayer UX)
	if p.positionMs > 3000 {
		p.mu.Unlock()
		return p.SeekMs(0)
	}
	prevIdx := p.currentIndex - 1
	if prevIdx < 0 {
		if p.repeat == RepeatAll {
			prevIdx = len(p.queue) - 1
		} else {
			p.mu.Unlock()
			return p.SeekMs(0)
		}
	}
	p.mu.Unlock()
	return p.loadTrackAtIndex(prevIdx, true, 0)
}

func (p *Player) SeekMs(positionMs int64) error {
	if positionMs < 0 {
		positionMs = 0
	}
	p.mu.Lock()
	if p.durationMs > 0 && positionMs > p.durationMs {
		positionMs = p.durationMs
	}
	p.positionMs = positionMs
	p.mu.Unlock()

	secs := float64(positionMs) / 1000.0
	if err := p.sendMPV("seek", secs, "absolute"); err != nil {
		return err
	}
	p.emit("seeked", positionMs)
	return nil
}

func (p *Player) SetVolume(vol float64) error {
	if vol < 0 {
		vol = 0
	}
	if vol > 100 {
		vol = 100
	}
	vol = math.Round(vol)
	p.mu.Lock()
	p.volume = vol
	if vol > 0 && p.muted {
		p.muted = false
		_ = p.sendMPV("set_property", "mute", false)
	}
	p.version++
	p.mu.Unlock()

	if err := p.sendMPV("set_property", "volume", vol); err != nil {
		return err
	}
	p.emit("state", 0)
	return nil
}

func (p *Player) ToggleMute() error {
	p.mu.Lock()
	next := !p.muted
	p.muted = next
	p.version++
	p.mu.Unlock()
	if err := p.sendMPV("set_property", "mute", next); err != nil {
		return err
	}
	p.emit("state", 0)
	return nil
}

func (p *Player) ToggleShuffle() {
	p.mu.Lock()
	p.shuffle = !p.shuffle
	if len(p.queue) > 1 && p.currentIndex >= 0 && p.currentIndex < len(p.queue) {
		curTrack := p.queue[p.currentIndex]
		if p.shuffle {
			origIdx := 0
			for i, t := range p.originalQueue {
				if t.ID == curTrack.ID {
					origIdx = i
					break
				}
			}
			p.queue = buildShuffledQueue(p.originalQueue, origIdx)
			p.currentIndex = 0
		} else {
			p.queue = make([]db.Track, len(p.originalQueue))
			copy(p.queue, p.originalQueue)
			p.currentIndex = 0
			for i, t := range p.queue {
				if t.ID == curTrack.ID {
					p.currentIndex = i
					break
				}
			}
		}
	}
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
	p.saveStateNow()
}

func (p *Player) CycleRepeat() {
	p.mu.Lock()
	switch p.repeat {
	case RepeatOff:
		p.repeat = RepeatAll
	case RepeatAll:
		p.repeat = RepeatOne
	default:
		p.repeat = RepeatOff
	}
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
	p.saveStateNow()
}

func (p *Player) SetRepeat(mode RepeatMode) {
	if mode != RepeatOff && mode != RepeatAll && mode != RepeatOne {
		return
	}
	p.mu.Lock()
	p.repeat = mode
	p.version++
	p.mu.Unlock()
	p.emit("state", 0)
	p.saveStateNow()
}

// RefreshTrackMetadata updates cached track objects in the active queue after metadata/lyrics edits.
func (p *Player) RefreshTrackMetadata(updated db.Track) {
	p.mu.Lock()
	changed := false
	for i := range p.queue {
		if p.queue[i].ID == updated.ID {
			p.queue[i] = updated
			changed = true
		}
	}
	for i := range p.originalQueue {
		if p.originalQueue[i].ID == updated.ID {
			p.originalQueue[i] = updated
		}
	}
	if changed {
		p.version++
	}
	p.mu.Unlock()
	if changed {
		p.emit("state", 0)
	}
}

// RestoreSavedState restores the last played album/track paused at its saved position.
func (p *Player) RestoreSavedState(database *db.Database) {
	data, err := os.ReadFile(config.PlaybackStatePath())
	if err != nil {
		return
	}
	var saved savedPlaybackState
	if err := json.Unmarshal(data, &saved); err != nil {
		return
	}

	p.mu.Lock()
	if saved.Volume >= 0 && saved.Volume <= 100 {
		p.volume = saved.Volume
		_ = p.sendMPV("set_property", "volume", p.volume)
	}
	if saved.Repeat == RepeatOff || saved.Repeat == RepeatAll || saved.Repeat == RepeatOne {
		p.repeat = saved.Repeat
	}
	p.shuffle = saved.Shuffle
	p.mu.Unlock()

	if saved.AlbumID <= 0 || saved.TrackID <= 0 {
		return
	}
	albumEntry, err := database.GetAlbumWithTracks(saved.AlbumID)
	if err != nil || len(albumEntry.Tracks) == 0 {
		return
	}
	startIdx := 0
	for i, t := range albumEntry.Tracks {
		if t.ID == saved.TrackID {
			startIdx = i
			break
		}
	}

	p.mu.Lock()
	p.originalQueue = make([]db.Track, len(albumEntry.Tracks))
	copy(p.originalQueue, albumEntry.Tracks)
	if p.shuffle {
		p.queue = buildShuffledQueue(albumEntry.Tracks, startIdx)
		p.currentIndex = 0
	} else {
		p.queue = make([]db.Track, len(albumEntry.Tracks))
		copy(p.queue, albumEntry.Tracks)
		p.currentIndex = startIdx
	}
	idx := p.currentIndex
	p.mu.Unlock()

	_ = p.loadTrackAtIndex(idx, false, saved.PositionMs)
}

func (p *Player) persistLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-ticker.C:
			p.mu.Lock()
			changed := math.Abs(float64(p.positionMs-p.lastSavedPos)) > 2000 && p.currentIndex >= 0
			p.mu.Unlock()
			if changed {
				p.saveStateNow()
			}
		}
	}
}

func (p *Player) saveStateNow() {
	p.mu.Lock()
	var saved savedPlaybackState
	saved.Volume = p.volume
	saved.Shuffle = p.shuffle
	saved.Repeat = p.repeat
	if p.currentIndex >= 0 && p.currentIndex < len(p.queue) {
		cur := p.queue[p.currentIndex]
		saved.AlbumID = cur.AlbumID
		saved.TrackID = cur.ID
		saved.PositionMs = p.positionMs
		p.lastSavedPos = p.positionMs
	}
	p.lastSaveTime = time.Now()
	p.mu.Unlock()

	if err := os.MkdirAll(config.StateDir(), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return
	}
	tmp := config.PlaybackStatePath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, config.PlaybackStatePath())
	}
}

func buildShuffledQueue(tracks []db.Track, startIndex int) []db.Track {
	if len(tracks) <= 1 {
		out := make([]db.Track, len(tracks))
		copy(out, tracks)
		return out
	}
	out := make([]db.Track, 0, len(tracks))
	out = append(out, tracks[startIndex])
	rest := make([]db.Track, 0, len(tracks)-1)
	for i, t := range tracks {
		if i != startIndex {
			rest = append(rest, t)
		}
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	rng.Shuffle(len(rest), func(i, j int) {
		rest[i], rest[j] = rest[j], rest[i]
	})
	return append(out, rest...)
}
