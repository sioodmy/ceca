package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ceca/daemon/internal/config"
	"github.com/ceca/daemon/internal/importer"
	"github.com/ceca/daemon/internal/lyrics"
	"github.com/ceca/daemon/internal/organizer"
	"github.com/ceca/daemon/internal/palette"
)

func TestHTTPAPIContract(t *testing.T) {
	libDir := t.TempDir()
	pal := palette.NewExtractor()
	org, err := organizer.New(libDir, 128, false, pal)
	if err != nil {
		t.Fatalf("organizer.New: %v", err)
	}
	defer org.Close()

	// Seed one artist, album, track
	aid, err := org.DB().GetOrCreateArtist("Кино")
	if err != nil {
		t.Fatal(err)
	}
	y := 1988
	alid, err := org.DB().GetOrCreateAlbum(aid, "Группа крови", false, &y)
	if err != nil {
		t.Fatal(err)
	}
	albumDir := filepath.Join(libDir, "Кино", "Группа крови")
	_ = os.MkdirAll(albumDir, 0o755)
	audioRel := "Кино/Группа крови/01 - Группа крови.opus"
	_ = os.WriteFile(filepath.Join(libDir, filepath.FromSlash(audioRel)), []byte("OggS-dummy"), 0o644)
	tn, dn := 1, 1
	dur := 284.5
	tid, err := org.DB().UpsertTrack(alid, "Группа крови", &tn, &dn, &dur, audioRel, nil)
	if err != nil {
		t.Fatal(err)
	}

	s := &Server{
		cfg:       config.Config{LibraryDir: libDir, Bitrate: 128, Theme: "dark"},
		org:       org,
		palette:   pal,
		wsClients: make(map[*wsClient]struct{}),
		stopCh:    make(chan struct{}),
	}
	s.imp = importer.NewManager(org, nil, nil, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/library", s.handleGetLibrary)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("GET /api/tracks/{id}/lyrics", s.handleGetLyrics)
	mux.HandleFunc("PUT /api/tracks/{id}/lyrics", s.handleSaveLyrics)

	// 1. GET /api/library
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/library", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/library status = %d: %s", rec.Code, rec.Body.String())
	}
	var libResp struct {
		Albums []struct {
			Album struct {
				Title string `json:"title"`
			} `json:"album"`
		} `json:"albums"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &libResp); err != nil {
		t.Fatal(err)
	}
	if len(libResp.Albums) != 1 || libResp.Albums[0].Album.Title != "Группа крови" {
		t.Fatalf("unexpected library response: %+v", libResp)
	}

	// 2. PUT /api/tracks/{id}/lyrics -> saves YAML + updates DB
	saveBody, _ := json.Marshal(lyrics.SyncedLyrics{
		Lines: []lyrics.Line{
			{Time: 12.34, Text: "Тёплое место, но улицы ждут"},
		},
	})
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodPut, "/api/tracks/1/lyrics", bytes.NewReader(saveBody)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("PUT lyrics status = %d: %s", rec2.Code, rec2.Body.String())
	}
	_ = tid

	// 3. GET /api/tracks/1/lyrics
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/api/tracks/1/lyrics", nil))
	if rec3.Code != http.StatusOK {
		t.Fatalf("GET lyrics status = %d", rec3.Code)
	}
	var gotLyr lyrics.SyncedLyrics
	if err := json.Unmarshal(rec3.Body.Bytes(), &gotLyr); err != nil {
		t.Fatal(err)
	}
	if len(gotLyr.Lines) != 1 || gotLyr.Lines[0].Transliteration == "" {
		t.Fatalf("expected 1 line with Cyrillic transliteration, got %+v", gotLyr)
	}

	// 4. GET /api/search?q=группа
	rec4 := httptest.NewRecorder()
	mux.ServeHTTP(rec4, httptest.NewRequest(http.MethodGet, "/api/search?q=%D0%B3%D1%80%D1%83%D0%BF%D0%BF%D0%B0", nil))
	if rec4.Code != http.StatusOK {
		t.Fatalf("GET search status = %d", rec4.Code)
	}
}
