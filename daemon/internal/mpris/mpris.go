package mpris

import (
	"fmt"
	"net/url"
	"path/filepath"
	"sync"

	"github.com/ceca/daemon/internal/audio"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	busName    = "org.mpris.MediaPlayer2.ceca"
	objectPath = dbus.ObjectPath("/org/mpris/MediaPlayer2")
)

// Server exposes Ceca on the Linux session D-Bus via MPRIS2 so media keys,
// playerctl, Waybar, and Hyprlock control playback even when the desktop window is closed.
type Server struct {
	mu         sync.Mutex
	conn       *dbus.Conn
	props      *prop.Properties
	player     *audio.Player
	libraryDir string
	onRaise    func()
	onQuit     func()
	subCh      chan audio.Event
	stopCh     chan struct{}
}

func Start(player *audio.Player, libraryDir string, onRaise, onQuit func()) (*Server, error) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return nil, err
	}

	reply, err := conn.RequestName(busName, dbus.NameFlagReplaceExisting)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		_ = conn.Close()
		return nil, fmt.Errorf("mpris bus name already owned")
	}

	s := &Server{
		conn:       conn,
		player:     player,
		libraryDir: libraryDir,
		onRaise:    onRaise,
		onQuit:     onQuit,
		stopCh:     make(chan struct{}),
	}

	rootObj := &mprisRoot{srv: s}
	playerObj := &mprisPlayer{srv: s}

	if err := conn.Export(rootObj, objectPath, "org.mpris.MediaPlayer2"); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.Export(playerObj, objectPath, "org.mpris.MediaPlayer2.Player"); err != nil {
		_ = conn.Close()
		return nil, err
	}

	st := player.State()
	propsSpec := prop.Map{
		"org.mpris.MediaPlayer2": {
			"CanQuit":             {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanRaise":            {Value: false, Writable: false, Emit: prop.EmitTrue},
			"HasTrackList":        {Value: false, Writable: false, Emit: prop.EmitTrue},
			"Identity":            {Value: "Ceca", Writable: false, Emit: prop.EmitTrue},
			"DesktopEntry":        {Value: "dev.ceca.player", Writable: false, Emit: prop.EmitTrue},
			"SupportedUriSchemes": {Value: []string{"file"}, Writable: false, Emit: prop.EmitTrue},
			"SupportedMimeTypes":  {Value: []string{"audio/ogg", "audio/opus", "audio/mpeg", "audio/flac"}, Writable: false, Emit: prop.EmitTrue},
		},
		"org.mpris.MediaPlayer2.Player": {
			"PlaybackStatus": {Value: playbackStatusString(st), Writable: false, Emit: prop.EmitTrue},
			"LoopStatus": {
				Value:    loopStatusString(st.Repeat),
				Writable: true,
				Emit:     prop.EmitTrue,
				Callback: func(c *prop.Change) *dbus.Error {
					if v, ok := c.Value.(string); ok {
						switch v {
						case "Track":
							s.player.SetRepeat(audio.RepeatOne)
						case "Playlist":
							s.player.SetRepeat(audio.RepeatAll)
						default:
							s.player.SetRepeat(audio.RepeatOff)
						}
					}
					return nil
				},
			},
			"Rate": {Value: 1.0, Writable: true, Emit: prop.EmitTrue},
			"Shuffle": {
				Value:    st.Shuffle,
				Writable: true,
				Emit:     prop.EmitTrue,
				Callback: func(c *prop.Change) *dbus.Error {
					if v, ok := c.Value.(bool); ok {
						if s.player.State().Shuffle != v {
							s.player.ToggleShuffle()
						}
					}
					return nil
				},
			},
			"Metadata": {Value: s.buildMetadata(st), Writable: false, Emit: prop.EmitTrue},
			"Volume": {
				Value:    st.Volume / 100.0,
				Writable: true,
				Emit:     prop.EmitTrue,
				Callback: func(c *prop.Change) *dbus.Error {
					if v, ok := c.Value.(float64); ok {
						_ = s.player.SetVolume(v * 100.0)
					}
					return nil
				},
			},
			"Position":      {Value: st.PositionMs * 1000, Writable: false, Emit: prop.EmitFalse},
			"MinimumRate":   {Value: 1.0, Writable: false, Emit: prop.EmitTrue},
			"MaximumRate":   {Value: 1.0, Writable: false, Emit: prop.EmitTrue},
			"CanGoNext":     {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanGoPrevious": {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanPlay":       {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanPause":      {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanSeek":       {Value: true, Writable: false, Emit: prop.EmitTrue},
			"CanControl":    {Value: true, Writable: false, Emit: prop.EmitTrue},
		},
	}

	props, err := prop.Export(conn, objectPath, propsSpec)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	s.props = props

	node := &introspect.Node{
		Name: string(objectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name:       "org.mpris.MediaPlayer2",
				Methods:    introspect.Methods(rootObj),
				Properties: props.Introspection("org.mpris.MediaPlayer2"),
			},
			{
				Name:       "org.mpris.MediaPlayer2.Player",
				Methods:    introspect.Methods(playerObj),
				Properties: props.Introspection("org.mpris.MediaPlayer2.Player"),
				Signals: []introspect.Signal{
					{
						Name: "Seeked",
						Args: []introspect.Arg{{Name: "Position", Type: "x"}},
					},
				},
			},
		},
	}
	_ = conn.Export(introspect.NewIntrospectable(node), objectPath, "org.freedesktop.DBus.Introspectable")

	s.subCh = player.Subscribe()
	go s.syncLoop()

	return s, nil
}

func (s *Server) SetLibraryDir(dir string) {
	s.mu.Lock()
	s.libraryDir = dir
	s.mu.Unlock()
}

func (s *Server) Close() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	if s.subCh != nil {
		s.player.Unsubscribe(s.subCh)
	}
	if s.conn != nil {
		_ = s.conn.Close()
	}
}

func (s *Server) syncLoop() {
	for {
		select {
		case <-s.stopCh:
			return
		case ev, ok := <-s.subCh:
			if !ok {
				return
			}
			st := ev.State
			s.props.SetMust("org.mpris.MediaPlayer2.Player", "Position", st.PositionMs*1000)
			if ev.Type == "seeked" {
				_ = s.conn.Emit(objectPath, "org.mpris.MediaPlayer2.Player.Seeked", ev.SeekedMs*1000)
			}
			if ev.Type == "state" {
				s.props.SetMust("org.mpris.MediaPlayer2.Player", "PlaybackStatus", playbackStatusString(st))
				s.props.SetMust("org.mpris.MediaPlayer2.Player", "LoopStatus", loopStatusString(st.Repeat))
				s.props.SetMust("org.mpris.MediaPlayer2.Player", "Shuffle", st.Shuffle)
				s.props.SetMust("org.mpris.MediaPlayer2.Player", "Volume", st.Volume/100.0)
				s.props.SetMust("org.mpris.MediaPlayer2.Player", "Metadata", s.buildMetadata(st))
			}
		}
	}
}

func (s *Server) buildMetadata(st audio.PlaybackState) map[string]dbus.Variant {
	meta := map[string]dbus.Variant{}
	if st.CurrentTrack == nil {
		return meta
	}
	t := st.CurrentTrack
	meta["mpris:trackid"] = dbus.MakeVariant(dbus.ObjectPath(fmt.Sprintf("/dev/ceca/track/%d", t.ID)))
	meta["xesam:title"] = dbus.MakeVariant(t.Title)
	meta["xesam:artist"] = dbus.MakeVariant([]string{t.ArtistName})
	meta["xesam:album"] = dbus.MakeVariant(t.AlbumTitle)
	if st.DurationMs > 0 {
		meta["mpris:length"] = dbus.MakeVariant(st.DurationMs * 1000)
	}
	if t.TrackNumber != nil {
		meta["xesam:trackNumber"] = dbus.MakeVariant(int32(*t.TrackNumber))
	}
	s.mu.Lock()
	libDir := s.libraryDir
	s.mu.Unlock()
	if t.CoverPath != nil && *t.CoverPath != "" && libDir != "" {
		abs := filepath.Join(libDir, filepath.FromSlash(*t.CoverPath))
		u := url.URL{Scheme: "file", Path: abs}
		meta["mpris:artUrl"] = dbus.MakeVariant(u.String())
	}
	return meta
}

func playbackStatusString(st audio.PlaybackState) string {
	if st.CurrentTrack == nil {
		return "Stopped"
	}
	if st.IsPlaying {
		return "Playing"
	}
	return "Paused"
}

func loopStatusString(r audio.RepeatMode) string {
	switch r {
	case audio.RepeatOne:
		return "Track"
	case audio.RepeatAll:
		return "Playlist"
	default:
		return "None"
	}
}

type mprisRoot struct{ srv *Server }

func (r *mprisRoot) Raise() *dbus.Error {
	if r.srv.onRaise != nil {
		go r.srv.onRaise()
	}
	return nil
}

func (r *mprisRoot) Quit() *dbus.Error {
	if r.srv.onQuit != nil {
		go r.srv.onQuit()
	}
	return nil
}

type mprisPlayer struct{ srv *Server }

func (p *mprisPlayer) Next() *dbus.Error {
	_ = p.srv.player.Next()
	return nil
}

func (p *mprisPlayer) Previous() *dbus.Error {
	_ = p.srv.player.Previous()
	return nil
}

func (p *mprisPlayer) Pause() *dbus.Error {
	_ = p.srv.player.Pause()
	return nil
}

func (p *mprisPlayer) PlayPause() *dbus.Error {
	_ = p.srv.player.TogglePlayPause()
	return nil
}

func (p *mprisPlayer) Stop() *dbus.Error {
	_ = p.srv.player.Stop()
	return nil
}

func (p *mprisPlayer) Play() *dbus.Error {
	_ = p.srv.player.Play()
	return nil
}

func (p *mprisPlayer) Seek(offsetUs int64) *dbus.Error {
	cur := p.srv.player.State().PositionMs
	_ = p.srv.player.SeekMs(cur + offsetUs/1000)
	return nil
}

func (p *mprisPlayer) SetPosition(_ dbus.ObjectPath, positionUs int64) *dbus.Error {
	_ = p.srv.player.SeekMs(positionUs / 1000)
	return nil
}

func (p *mprisPlayer) OpenUri(_ string) *dbus.Error {
	return nil
}
