package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ceca/daemon/internal/audio"
	"github.com/ceca/daemon/internal/config"
	"github.com/ceca/daemon/internal/mpris"
	"github.com/ceca/daemon/internal/organizer"
	"github.com/ceca/daemon/internal/outputs"
	"github.com/ceca/daemon/internal/palette"
	"github.com/ceca/daemon/internal/server"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "play", "pause", "toggle", "next", "prev", "stop", "status", "quit":
			runRemoteCommand(os.Args[1])
			return
		case "serve":
			os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		}
	}

	libraryFlag := flag.String("library", "", "Path to Ceca music library directory")
	portFlag := flag.Int("port", -1, "HTTP/WS port (default from config or 38421)")
	bitrateFlag := flag.Int("bitrate", -1, "Default Opus bitrate in kbps")
	flag.Parse()

	lockFile, err := config.AcquireInstanceLock()
	if err != nil {
		// Another cecad instance is already running; exit cleanly so callers can attach.
		if info, rerr := config.ReadDaemonInfo(); rerr == nil {
			log.Printf("cecad already running (pid=%d, url=%s)", info.PID, info.BaseURL)
			os.Exit(0)
		}
		log.Fatalf("failed to acquire daemon lock: %v", err)
	}
	defer func() {
		config.RemoveDaemonInfo()
		_ = lockFile.Close()
	}()

	cfg, err := config.Load()
	if err != nil {
		log.Printf("warning: failed to load config, using defaults: %v", err)
		cfg = config.DefaultConfig()
	}
	if *libraryFlag != "" {
		cfg.LibraryDir = *libraryFlag
	}
	if *portFlag >= 0 {
		cfg.Port = *portFlag
	}
	if *bitrateFlag > 0 {
		cfg.Bitrate = *bitrateFlag
	}

	pal := palette.NewExtractor()
	org, err := organizer.New(cfg.LibraryDir, cfg.Bitrate, cfg.AutoFetchLyrics, pal)
	if err != nil {
		log.Fatalf("failed to initialize library organizer at %s: %v", cfg.LibraryDir, err)
	}
	defer org.Close()

	cfg.LibraryDir = org.LibraryDir()
	_ = config.Save(cfg)

	player, err := audio.NewPlayer(org.LibraryDir())
	if err != nil {
		log.Fatalf("failed to initialize mpv audio backend: %v", err)
	}
	defer player.Close()

	// Restore last track/queue paused
	player.RestoreSavedState(org.DB())

	outMon := outputs.NewMonitor()
	defer outMon.Close()

	quitCh := make(chan struct{}, 1)
	triggerQuit := func() {
		select {
		case quitCh <- struct{}{}:
		default:
		}
	}

	mprisSrv, err := mpris.Start(player, org.LibraryDir(), nil, triggerQuit)
	if err != nil {
		log.Printf("note: MPRIS2 D-Bus registration skipped: %v", err)
	} else {
		defer mprisSrv.Close()
	}

	token := randomToken()
	srv := server.New(cfg, org, player, outMon, mprisSrv, pal, token, triggerQuit)
	actualPort, err := srv.Start(cfg.Port)
	if err != nil {
		log.Fatalf("failed to start daemon HTTP server: %v", err)
	}
	defer srv.Close()

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
	if err := config.WriteDaemonInfo(config.DaemonInfo{
		PID:        os.Getpid(),
		Port:       actualPort,
		BaseURL:    baseURL,
		Token:      token,
		LibraryDir: org.LibraryDir(),
	}); err != nil {
		log.Printf("warning: failed to write daemon info: %v", err)
	}

	log.Printf("cecad ready on %s (library: %s)", baseURL, org.LibraryDir())

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("cecad shutting down on signal %v", sig)
	case <-quitCh:
		log.Printf("cecad shutting down on request")
	}
}

func runRemoteCommand(cmd string) {
	info, err := config.ReadDaemonInfo()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cecad is not running")
		os.Exit(1)
	}
	client := &http.Client{Timeout: 3 * time.Second}

	var method, endpoint string
	switch cmd {
	case "status":
		method, endpoint = http.MethodGet, "/api/playback"
	case "play":
		method, endpoint = http.MethodPost, "/api/playback/play"
	case "pause":
		method, endpoint = http.MethodPost, "/api/playback/pause"
	case "toggle":
		method, endpoint = http.MethodPost, "/api/playback/toggle"
	case "next":
		method, endpoint = http.MethodPost, "/api/playback/next"
	case "prev":
		method, endpoint = http.MethodPost, "/api/playback/prev"
	case "stop":
		method, endpoint = http.MethodPost, "/api/playback/stop"
	case "quit":
		method, endpoint = http.MethodPost, "/api/daemon/quit"
	}

	req, err := http.NewRequest(method, info.BaseURL+endpoint, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot reach cecad: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if cmd == "status" {
		var st audio.PlaybackState
		if json.Unmarshal(body, &st) == nil {
			if st.CurrentTrack == nil {
				fmt.Println("Stopped")
			} else {
				stateLabel := "Paused"
				if st.IsPlaying {
					stateLabel = "Playing"
				}
				fmt.Printf("%s: %s — %s (%s)\n", stateLabel, st.CurrentTrack.ArtistName, st.CurrentTrack.Title, st.CurrentTrack.AlbumTitle)
			}
			return
		}
	}
	if resp.StatusCode >= 300 {
		fmt.Fprintf(os.Stderr, "daemon error (%d): %s\n", resp.StatusCode, string(body))
		os.Exit(1)
	}
}

func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
