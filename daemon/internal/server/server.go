package server

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ceca/daemon/internal/audio"
	"github.com/ceca/daemon/internal/config"
	"github.com/ceca/daemon/internal/db"
	"github.com/ceca/daemon/internal/importer"
	"github.com/ceca/daemon/internal/lyrics"
	"github.com/ceca/daemon/internal/media"
	"github.com/ceca/daemon/internal/mpris"
	"github.com/ceca/daemon/internal/organizer"
	"github.com/ceca/daemon/internal/outputs"
	"github.com/ceca/daemon/internal/palette"
	"github.com/ceca/daemon/internal/search"
	"github.com/gorilla/websocket"
)

//go:embed all:webdist
var embeddedWebFS embed.FS

type WSMessage struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type Server struct {
	mu      sync.RWMutex
	cfg     config.Config
	org     *organizer.Organizer
	player  *audio.Player
	outputs *outputs.Monitor
	mpris   *mpris.Server
	imp     *importer.Manager
	palette *palette.Extractor
	onQuit  func()

	// WebSocket clients
	wsMu      sync.Mutex
	wsClients map[*wsClient]struct{}

	httpServer *http.Server
	listener   net.Listener
	port       int
	token      string
	stopCh     chan struct{}
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func New(
	cfg config.Config,
	org *organizer.Organizer,
	player *audio.Player,
	outMon *outputs.Monitor,
	mprisSrv *mpris.Server,
	pal *palette.Extractor,
	token string,
	onQuit func(),
) *Server {
	s := &Server{
		cfg:       cfg,
		org:       org,
		player:    player,
		outputs:   outMon,
		mpris:     mprisSrv,
		palette:   pal,
		token:     token,
		onQuit:    onQuit,
		wsClients: make(map[*wsClient]struct{}),
		stopCh:    make(chan struct{}),
	}

	s.imp = importer.NewManager(
		org,
		func(jobs []importer.Job) {
			s.Broadcast("jobs", jobs)
		},
		func() {
			s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
		},
		func() {
			s.Broadcast("staged_changed", map[string]any{"ts": time.Now().UnixMilli()})
		},
	)

	go s.forwardPlayerEvents()
	go s.forwardOutputEvents()

	return s
}

func (s *Server) Start(port int) (int, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Fall back to ephemeral port if default port is busy
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
	}
	s.listener = ln
	s.port = ln.Addr().(*net.TCPAddr).Port

	mux := http.NewServeMux()
	s.registerRoutes(mux)

	s.httpServer = &http.Server{
		Handler:           corsMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = s.httpServer.Serve(ln)
	}()

	return s.port, nil
}

func (s *Server) Close() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	if s.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.httpServer.Shutdown(ctx)
		cancel()
	}
	s.wsMu.Lock()
	for c := range s.wsClients {
		_ = c.conn.Close()
	}
	s.wsClients = make(map[*wsClient]struct{})
	s.wsMu.Unlock()
}

func (s *Server) Broadcast(msgType string, payload any) {
	data, err := json.Marshal(WSMessage{Type: msgType, Payload: payload})
	if err != nil {
		return
	}
	s.wsMu.Lock()
	for c := range s.wsClients {
		select {
		case c.send <- data:
		default:
		}
	}
	s.wsMu.Unlock()
}

func (s *Server) forwardPlayerEvents() {
	ch := s.player.Subscribe()
	defer s.player.Unsubscribe(ch)
	for {
		select {
		case <-s.stopCh:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Type == "position" {
				s.Broadcast("position", map[string]any{
					"position_ms": ev.State.PositionMs,
					"duration_ms": ev.State.DurationMs,
					"is_playing":  ev.State.IsPlaying,
				})
			} else {
				s.Broadcast("playback", ev.State)
			}
		}
	}
}

func (s *Server) forwardOutputEvents() {
	ch := s.outputs.Subscribe()
	defer s.outputs.Unsubscribe(ch)
	for {
		select {
		case <-s.stopCh:
			return
		case st, ok := <-ch:
			if !ok {
				return
			}
			s.Broadcast("outputs", st)
		}
	}
}

func (s *Server) getOrg() *organizer.Organizer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.org
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	// Health & Daemon
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/ws", s.handleWS)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handleUpdateSettings)
	mux.HandleFunc("POST /api/daemon/quit", s.handleDaemonQuit)

	// Library
	mux.HandleFunc("GET /api/library", s.handleGetLibrary)
	mux.HandleFunc("GET /api/stats", s.handleGetStats)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("POST /api/library/refresh", s.handleRefreshLibrary)
	mux.HandleFunc("POST /api/library/rebuild", s.handleRebuildLibrary)

	// Albums
	mux.HandleFunc("GET /api/albums/{id}", s.handleGetAlbum)
	mux.HandleFunc("PUT /api/albums/{id}", s.handleUpdateAlbum)
	mux.HandleFunc("DELETE /api/albums/{id}", s.handleDeleteAlbum)
	mux.HandleFunc("PUT /api/albums/{id}/cover", s.handleUploadAlbumCover)
	mux.HandleFunc("POST /api/albums/{id}/reorder", s.handleReorderAlbum)

	// Tracks
	mux.HandleFunc("GET /api/tracks/{id}", s.handleGetTrack)
	mux.HandleFunc("PUT /api/tracks/{id}", s.handleUpdateTrack)
	mux.HandleFunc("DELETE /api/tracks/{id}", s.handleDeleteTrack)
	mux.HandleFunc("GET /api/tracks/{id}/stream", s.handleStreamTrack)
	mux.HandleFunc("GET /api/tracks/{id}/peaks", s.handleTrackPeaks)

	// Lyrics
	mux.HandleFunc("GET /api/tracks/{id}/lyrics", s.handleGetLyrics)
	mux.HandleFunc("PUT /api/tracks/{id}/lyrics", s.handleSaveLyrics)
	mux.HandleFunc("DELETE /api/tracks/{id}/lyrics", s.handleDeleteLyrics)
	mux.HandleFunc("POST /api/tracks/{id}/lyrics/search", s.handleSearchLyrics)
	mux.HandleFunc("POST /api/tracks/{id}/lyrics/refetch", s.handleRefetchLyrics)

	// Covers
	mux.HandleFunc("GET /api/cover/{path...}", s.handleServeCover)

	// Playback
	mux.HandleFunc("GET /api/playback", s.handleGetPlayback)
	mux.HandleFunc("POST /api/playback/play-album", s.handlePlayAlbum)
	mux.HandleFunc("POST /api/playback/play-track", s.handlePlayTrack)
	mux.HandleFunc("POST /api/playback/toggle", s.handleTogglePlay)
	mux.HandleFunc("POST /api/playback/play", s.handlePlay)
	mux.HandleFunc("POST /api/playback/pause", s.handlePause)
	mux.HandleFunc("POST /api/playback/stop", s.handleStop)
	mux.HandleFunc("POST /api/playback/next", s.handleNext)
	mux.HandleFunc("POST /api/playback/prev", s.handlePrev)
	mux.HandleFunc("POST /api/playback/seek", s.handleSeek)
	mux.HandleFunc("POST /api/playback/volume", s.handleVolume)
	mux.HandleFunc("POST /api/playback/mute", s.handleMute)
	mux.HandleFunc("POST /api/playback/shuffle", s.handleShuffle)
	mux.HandleFunc("POST /api/playback/repeat", s.handleRepeat)
	mux.HandleFunc("POST /api/playback/queue/jump", s.handleQueueJump)
	mux.HandleFunc("POST /api/playback/queue/add", s.handleQueueAdd)
	mux.HandleFunc("POST /api/playback/queue/next", s.handleQueueNext)
	mux.HandleFunc("DELETE /api/playback/queue/{index}", s.handleQueueRemove)

	// Audio outputs
	mux.HandleFunc("GET /api/outputs", s.handleGetOutputs)
	mux.HandleFunc("POST /api/outputs/select", s.handleSelectOutput)

	// Import & Staging
	mux.HandleFunc("GET /api/jobs", s.handleGetJobs)
	mux.HandleFunc("DELETE /api/jobs/{id}", s.handleCancelJob)
	mux.HandleFunc("POST /api/jobs/clear", s.handleClearJobs)
	mux.HandleFunc("POST /api/import/paths", s.handleImportPaths)
	mux.HandleFunc("POST /api/import/upload", s.handleImportUpload)
	mux.HandleFunc("POST /api/import/url", s.handleImportURL)
	mux.HandleFunc("POST /api/import/torrent", s.handleImportTorrent)
	mux.HandleFunc("GET /api/staged", s.handleListStaged)
	mux.HandleFunc("PUT /api/staged/file", s.handleUpdateStaged)
	mux.HandleFunc("POST /api/staged/batch", s.handleBatchUpdateStaged)
	mux.HandleFunc("DELETE /api/staged/file", s.handleDeleteStaged)
	mux.HandleFunc("GET /api/staged/cover", s.handleStagedCover)
	mux.HandleFunc("POST /api/staged/process", s.handleProcessStaged)

	// Frontend SPA static files
	mux.Handle("/", s.spaHandler())
}

func (s *Server) spaHandler() http.Handler {
	sub, err := fs.Sub(embeddedWebFS, "webdist")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		if f, err := sub.Open(clean); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// SPA fallback
		if data, err := fs.ReadFile(sub, "index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
		http.Error(w, "Ceca frontend bundle not built yet", http.StatusNotFound)
	})
}

// --- Handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"pid":         os.Getpid(),
		"port":        s.port,
		"library_dir": cfg.LibraryDir,
	})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	client := &wsClient{
		conn: conn,
		send: make(chan []byte, 32),
	}

	s.wsMu.Lock()
	s.wsClients[client] = struct{}{}
	s.wsMu.Unlock()

	// Send immediate snapshot
	initial := []WSMessage{
		{Type: "playback", Payload: s.player.State()},
		{Type: "outputs", Payload: s.outputs.State()},
		{Type: "jobs", Payload: s.imp.Jobs()},
	}
	for _, msg := range initial {
		if data, err := json.Marshal(msg); err == nil {
			client.send <- data
		}
	}

	go func() {
		defer func() {
			s.wsMu.Lock()
			delete(s.wsClients, client)
			s.wsMu.Unlock()
			_ = conn.Close()
		}()
		for data := range client.send {
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
				return
			}
		}
	}()

	// Drain reader until client disconnects
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			s.wsMu.Lock()
			delete(s.wsClients, client)
			s.wsMu.Unlock()
			close(client.send)
			return
		}
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var next config.Config
	if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings payload")
		return
	}

	s.mu.Lock()
	oldCfg := s.cfg
	if next.LibraryDir == "" {
		next.LibraryDir = oldCfg.LibraryDir
	}
	if next.Bitrate < 32 || next.Bitrate > 512 {
		next.Bitrate = oldCfg.Bitrate
	}
	if next.Theme != "dark" && next.Theme != "light" && next.Theme != "system" {
		next.Theme = oldCfg.Theme
	}
	next.Port = oldCfg.Port

	libraryChanged := filepath.Clean(next.LibraryDir) != filepath.Clean(oldCfg.LibraryDir)
	if libraryChanged {
		newOrg, err := organizer.New(next.LibraryDir, next.Bitrate, next.AutoFetchLyrics, s.palette)
		if err != nil {
			s.mu.Unlock()
			writeError(w, http.StatusBadRequest, "nie udało się otworzyć biblioteki: "+err.Error())
			return
		}
		oldOrg := s.org
		s.org = newOrg
		s.imp.SetOrganizer(newOrg)
		s.player.SetLibraryDir(newOrg.LibraryDir())
		if s.mpris != nil {
			s.mpris.SetLibraryDir(newOrg.LibraryDir())
		}
		if oldOrg != nil {
			_ = oldOrg.Close()
		}
	} else {
		s.org.SetOptions(next.Bitrate, next.AutoFetchLyrics)
	}

	s.cfg = next
	s.mu.Unlock()

	_ = config.Save(next)
	if libraryChanged {
		s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
		s.Broadcast("staged_changed", map[string]any{"ts": time.Now().UnixMilli()})
	}
	writeJSON(w, http.StatusOK, next)
}

func (s *Server) handleDaemonQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "shutting_down"})
	if s.onQuit != nil {
		go func() {
			time.Sleep(150 * time.Millisecond)
			s.onQuit()
		}()
	}
}

func (s *Server) handleGetLibrary(w http.ResponseWriter, r *http.Request) {
	org := s.getOrg()
	albums, err := org.DB().GetAllAlbumsWithTracks()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	albums = org.EnrichAlbumsWithAccents(albums)
	stats, _ := org.DB().GetStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"albums":      albums,
		"stats":       stats,
		"library_dir": org.LibraryDir(),
	})
}

func (s *Server) handleGetStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.getOrg().DB().GetStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	org := s.getOrg()
	albums, err := org.DB().GetAllAlbumsWithTracks()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	albums = org.EnrichAlbumsWithAccents(albums)
	writeJSON(w, http.StatusOK, search.Match(q, albums))
}

func (s *Server) handleRefreshLibrary(w http.ResponseWriter, r *http.Request) {
	org := s.getOrg()
	removed, err := org.DB().VerifyFiles(org.LibraryDir())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

func (s *Server) handleRebuildLibrary(w http.ResponseWriter, r *http.Request) {
	org := s.getOrg()
	if err := org.RebuildDatabase(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_, _ = org.DB().VerifyFiles(org.LibraryDir())
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, map[string]string{"status": "rebuilt"})
}

func (s *Server) handleGetAlbum(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid album id")
		return
	}
	org := s.getOrg()
	entry, err := org.DB().GetAlbumWithTracks(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "album not found")
		return
	}
	if coverAbs := org.ResolveCoverAbsPath(org.LibraryDir(), entry.Album.CoverPath, entry.Tracks); coverAbs != "" {
		entry.Album.Accent = org.Palette().Extract(coverAbs)
	}
	writeJSON(w, http.StatusOK, entry)
}

func (s *Server) handleUpdateAlbum(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid album id")
		return
	}
	var upd organizer.AlbumUpdate
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	org := s.getOrg()
	updated, err := org.UpdateAlbumMetadata(r.Context(), id, upd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.player != nil {
		for _, t := range updated.Tracks {
			s.player.RefreshTrackMetadata(t)
		}
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteAlbum(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid album id")
		return
	}
	if err := s.getOrg().DeleteAlbum(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleUploadAlbumCover(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid album id")
		return
	}

	var imgBytes []byte
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(20 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "missing file field")
			return
		}
		defer file.Close()
		imgBytes, err = io.ReadAll(io.LimitReader(file, 20<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if strings.HasPrefix(ct, "application/json") {
		var body struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Path == "" {
			writeError(w, http.StatusBadRequest, "missing cover file path")
			return
		}
		imgBytes, err = os.ReadFile(body.Path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		imgBytes, err = io.ReadAll(io.LimitReader(r.Body, 20<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	updated, err := s.getOrg().UploadAlbumCover(id, imgBytes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.player != nil {
		for _, t := range updated.Tracks {
			s.player.RefreshTrackMetadata(t)
		}
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleReorderAlbum(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid album id")
		return
	}
	var body struct {
		Tracks []organizer.TrackOrderItem `json:"tracks"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	updated, err := s.getOrg().ReorderAlbumTracks(r.Context(), id, body.Tracks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.player != nil {
		for _, t := range updated.Tracks {
			s.player.RefreshTrackMetadata(t)
		}
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleGetTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	track, err := s.getOrg().DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	writeJSON(w, http.StatusOK, track)
}

func (s *Server) handleUpdateTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	var upd organizer.TrackUpdate
	if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	updated, err := s.getOrg().UpdateTrackFullMetadata(r.Context(), id, upd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.player != nil {
		s.player.RefreshTrackMetadata(*updated)
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	if err := s.getOrg().DeleteTrack(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleStreamTrack(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid track id", http.StatusBadRequest)
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	fullPath := filepath.Join(org.LibraryDir(), filepath.FromSlash(track.FilePath))
	f, err := os.Open(fullPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(strings.ToLower(fullPath), ".opus") {
		w.Header().Set("Content-Type", "audio/ogg")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) handleTrackPeaks(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	fullPath := filepath.Join(org.LibraryDir(), filepath.FromSlash(track.FilePath))
	peaks, err := media.ExtractWaveformPeaks(r.Context(), fullPath, 280)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, http.StatusOK, map[string]any{"peaks": peaks})
}

// --- Lyrics ---

func (s *Server) handleGetLyrics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	existing := lyrics.ResolveExistingPath(org.LibraryDir(), track.LyricsPath, track.FilePath, track.Title)
	if existing == "" {
		writeJSON(w, http.StatusOK, lyrics.SyncedLyrics{Lines: []lyrics.Line{}})
		return
	}
	parsed, err := lyrics.LoadFile(existing)
	if err != nil {
		writeJSON(w, http.StatusOK, lyrics.SyncedLyrics{Lines: []lyrics.Line{}})
		return
	}
	writeJSON(w, http.StatusOK, parsed)
}

func (s *Server) handleSaveLyrics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	var payload lyrics.SyncedLyrics
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid lyrics body")
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}

	libDir := org.LibraryDir()
	var targetAbs string
	if track.LyricsPath != nil && *track.LyricsPath != "" {
		targetAbs = filepath.Join(libDir, filepath.FromSlash(*track.LyricsPath))
	} else {
		trackAbs := filepath.Join(libDir, filepath.FromSlash(track.FilePath))
		targetAbs = strings.TrimSuffix(trackAbs, filepath.Ext(trackAbs)) + ".yaml"
	}

	if err := lyrics.Save(payload, targetAbs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rel, err := filepath.Rel(libDir, targetAbs)
	if err == nil {
		relSlash := filepath.ToSlash(rel)
		_ = org.DB().UpdateTrackLyricsPath(id, &relSlash)
	}
	if updated, err := org.DB().GetTrack(id); err == nil {
		if s.player != nil {
			s.player.RefreshTrackMetadata(*updated)
		}
	}

	saved, _ := lyrics.LoadFile(targetAbs)
	s.Broadcast("lyrics_changed", map[string]any{"track_id": id})
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteLyrics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	if existing := lyrics.ResolveExistingPath(org.LibraryDir(), track.LyricsPath, track.FilePath, track.Title); existing != "" {
		_ = os.Remove(existing)
	}
	_ = org.DB().UpdateTrackLyricsPath(id, nil)
	if updated, err := org.DB().GetTrack(id); err == nil {
		if s.player != nil {
			s.player.RefreshTrackMetadata(*updated)
		}
	}
	s.Broadcast("lyrics_changed", map[string]any{"track_id": id})
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

type lyricsQueryReq struct {
	Title    string   `json:"title"`
	Artist   string   `json:"artist"`
	Album    string   `json:"album"`
	Duration *float64 `json:"duration"`
}

func (s *Server) handleSearchLyrics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	var req lyricsQueryReq
	_ = json.NewDecoder(r.Body).Decode(&req)

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = track.Title
	}
	artist := strings.TrimSpace(req.Artist)
	if artist == "" {
		artist = track.ArtistName
	}
	album := strings.TrimSpace(req.Album)
	if album == "" && !track.IsSingles {
		album = track.AlbumTitle
	}
	dur := req.Duration
	if dur == nil {
		dur = track.DurationSecs
	}

	candidates, err := lyrics.SearchLRCLIB(r.Context(), artist, title, album, dur)
	if err != nil {
		writeError(w, http.StatusBadGateway, "błąd połączenia z lrclib.net: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"candidates": candidates})
}

func (s *Server) handleRefetchLyrics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid track id")
		return
	}
	org := s.getOrg()
	track, err := org.DB().GetTrack(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	var req lyricsQueryReq
	_ = json.NewDecoder(r.Body).Decode(&req)

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = track.Title
	}
	artist := strings.TrimSpace(req.Artist)
	if artist == "" {
		artist = track.ArtistName
	}
	album := strings.TrimSpace(req.Album)
	if album == "" && !track.IsSingles {
		album = track.AlbumTitle
	}
	dur := req.Duration
	if dur == nil {
		dur = track.DurationSecs
	}

	fetched, err := lyrics.FetchBest(r.Context(), artist, title, album, dur)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if fetched == nil || len(fetched.Lines) == 0 {
		writeError(w, http.StatusNotFound, "nie znaleziono zsynchronizowanego tekstu w lrclib")
		return
	}

	libDir := org.LibraryDir()
	var targetAbs string
	if track.LyricsPath != nil && *track.LyricsPath != "" {
		targetAbs = filepath.Join(libDir, filepath.FromSlash(*track.LyricsPath))
	} else {
		trackAbs := filepath.Join(libDir, filepath.FromSlash(track.FilePath))
		targetAbs = strings.TrimSuffix(trackAbs, filepath.Ext(trackAbs)) + ".yaml"
	}
	if err := lyrics.Save(*fetched, targetAbs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rel, err := filepath.Rel(libDir, targetAbs); err == nil {
		relSlash := filepath.ToSlash(rel)
		_ = org.DB().UpdateTrackLyricsPath(id, &relSlash)
	}
	if updated, err := org.DB().GetTrack(id); err == nil {
		if s.player != nil {
			s.player.RefreshTrackMetadata(*updated)
		}
	}
	s.Broadcast("lyrics_changed", map[string]any{"track_id": id})
	s.Broadcast("library_changed", map[string]any{"ts": time.Now().UnixMilli()})
	writeJSON(w, http.StatusOK, fetched)
}

func (s *Server) handleServeCover(w http.ResponseWriter, r *http.Request) {
	relPath := r.PathValue("path")
	cleaned := filepath.Clean(filepath.FromSlash(relPath))
	if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	libDir := s.getOrg().LibraryDir()
	full := filepath.Join(libDir, cleaned)
	if !strings.HasPrefix(full, libDir+string(filepath.Separator)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// --- Playback ---

func (s *Server) handleGetPlayback(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handlePlayAlbum(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AlbumID    int64 `json:"album_id"`
		StartIndex int   `json:"start_index"`
		Shuffle    bool  `json:"shuffle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	entry, err := s.getOrg().DB().GetAlbumWithTracks(body.AlbumID)
	if err != nil || len(entry.Tracks) == 0 {
		writeError(w, http.StatusNotFound, "album not found")
		return
	}
	if err := s.player.PlayTracks(entry.Tracks, body.StartIndex, body.Shuffle); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handlePlayTrack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TrackID int64 `json:"track_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	database := s.getOrg().DB()
	track, err := database.GetTrack(body.TrackID)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	entry, err := database.GetAlbumWithTracks(track.AlbumID)
	if err != nil {
		if err := s.player.PlayTracks([]db.Track{*track}, 0, false); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, s.player.State())
		return
	}
	startIdx := 0
	for i, t := range entry.Tracks {
		if t.ID == track.ID {
			startIdx = i
			break
		}
	}
	if err := s.player.PlayTracks(entry.Tracks, startIdx, false); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleTogglePlay(w http.ResponseWriter, r *http.Request) {
	_ = s.player.TogglePlayPause()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handlePlay(w http.ResponseWriter, r *http.Request) {
	_ = s.player.Play()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	_ = s.player.Pause()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	_ = s.player.Stop()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleNext(w http.ResponseWriter, r *http.Request) {
	_ = s.player.Next()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handlePrev(w http.ResponseWriter, r *http.Request) {
	_ = s.player.Previous()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleSeek(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PositionMs int64 `json:"position_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	_ = s.player.SeekMs(body.PositionMs)
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleVolume(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Volume float64 `json:"volume"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	_ = s.player.SetVolume(body.Volume)
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleMute(w http.ResponseWriter, r *http.Request) {
	_ = s.player.ToggleMute()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleShuffle(w http.ResponseWriter, r *http.Request) {
	s.player.ToggleShuffle()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleRepeat(w http.ResponseWriter, r *http.Request) {
	s.player.CycleRepeat()
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleQueueJump(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Index int `json:"index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := s.player.JumpToQueueIndex(body.Index); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleQueueAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TrackID int64 `json:"track_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	track, err := s.getOrg().DB().GetTrack(body.TrackID)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	s.player.AddToQueue(*track)
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleQueueNext(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TrackID int64 `json:"track_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	track, err := s.getOrg().DB().GetTrack(body.TrackID)
	if err != nil {
		writeError(w, http.StatusNotFound, "track not found")
		return
	}
	s.player.EnqueueNext(*track)
	writeJSON(w, http.StatusOK, s.player.State())
}

func (s *Server) handleQueueRemove(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid index")
		return
	}
	s.player.RemoveFromQueue(idx)
	writeJSON(w, http.StatusOK, s.player.State())
}

// --- Outputs ---

func (s *Server) handleGetOutputs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.outputs.Refresh())
}

func (s *Server) handleSelectOutput(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := s.outputs.SetDefault(body.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.outputs.State())
}

// --- Import & Staging ---

func (s *Server) handleGetJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.imp.Jobs())
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.imp.CancelJob(id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

func (s *Server) handleClearJobs(w http.ResponseWriter, r *http.Request) {
	s.imp.ClearFinishedJobs()
	writeJSON(w, http.StatusOK, s.imp.Jobs())
}

func (s *Server) handleImportPaths(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "missing paths")
		return
	}
	jobs := s.imp.ImportLocalPaths(body.Paths)
	writeJSON(w, http.StatusAccepted, map[string]any{"jobs": jobs})
}

func (s *Server) handleImportUpload(w http.ResponseWriter, r *http.Request) {
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected multipart/form-data")
		return
	}
	jobs := make([]importer.Job, 0)
	uploaded := 0
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		fn := part.FileName()
		if fn == "" {
			_ = part.Close()
			continue
		}
		job, stageErr := s.imp.StageUploadedFile(fn, part)
		_ = part.Close()
		if stageErr != nil {
			writeError(w, http.StatusBadRequest, stageErr.Error())
			return
		}
		if job != nil {
			jobs = append(jobs, *job)
		}
		uploaded++
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"uploaded": uploaded, "jobs": jobs})
}

func (s *Server) handleImportURL(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.URL) == "" {
		writeError(w, http.StatusBadRequest, "missing url")
		return
	}
	job := s.imp.StartURLImport(body.URL)
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleImportTorrent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Source) == "" {
		writeError(w, http.StatusBadRequest, "missing torrent path or magnet link")
		return
	}
	job := s.imp.StartTorrentImport(body.Source)
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleListStaged(w http.ResponseWriter, r *http.Request) {
	files, err := s.imp.ListStagedFiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) handleUpdateStaged(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Filename string          `json:"filename"`
		IsSingle bool            `json:"is_single"`
		Meta     media.AudioMeta `json:"meta"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Filename == "" {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if err := s.imp.UpdateStagedFile(r.Context(), body.Filename, body.Meta, body.IsSingle); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (s *Server) handleBatchUpdateStaged(w http.ResponseWriter, r *http.Request) {
	var body importer.StagedBatchUpdate
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Filenames) == 0 {
		writeError(w, http.StatusBadRequest, "invalid batch update")
		return
	}
	if err := s.imp.BatchUpdateStagedFiles(r.Context(), body); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Server) handleDeleteStaged(w http.ResponseWriter, r *http.Request) {
	fn := r.URL.Query().Get("filename")
	if fn == "" {
		writeError(w, http.StatusBadRequest, "missing filename")
		return
	}
	if err := s.imp.DeleteStagedFile(fn); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleStagedCover(w http.ResponseWriter, r *http.Request) {
	fn := r.URL.Query().Get("filename")
	if fn == "" {
		http.NotFound(w, r)
		return
	}
	data, err := s.imp.ExtractStagedCover(r.Context(), fn)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleProcessStaged(w http.ResponseWriter, r *http.Request) {
	job := s.imp.StartProcessing()
	writeJSON(w, http.StatusAccepted, job)
}

// --- Helpers ---

func parseID(raw string) (int64, error) {
	return strconv.ParseInt(raw, 10, 64)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
