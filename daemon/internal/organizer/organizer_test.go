package organizer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ceca/daemon/internal/palette"
)

func TestParsePrimaryArtistAndSingleDetection(t *testing.T) {
	if got := ParsePrimaryArtist("Fagata; Josef Bratan"); got != "Fagata" {
		t.Fatalf("expected Fagata, got %q", got)
	}
	if got := ParsePrimaryArtist("Artist A, Artist B"); got != "Artist A" {
		t.Fatalf("expected Artist A, got %q", got)
	}
	if !IsSingleAlbum("", "Fagata") {
		t.Fatalf("empty album should be single")
	}
	if !IsSingleAlbum("WOW - Single", "Fagata") {
		t.Fatalf("'- Single' suffix should be single")
	}
	if !IsSingleAlbum("Singles", "Fagata") {
		t.Fatalf("'Singles' tag should be single")
	}
	if !IsSingleAlbum("Fagata Singles", "Fagata") {
		t.Fatalf("'<Artist> Singles' should be single")
	}
	if IsSingleAlbum("DEKADENTKA", "Fagata") {
		t.Fatalf("real album should not be single")
	}
}

func TestReorderAndSingleTrackNumbering(t *testing.T) {
	libDir := t.TempDir()
	org, err := New(libDir, 128, false, palette.NewExtractor())
	if err != nil {
		t.Fatalf("New organizer: %v", err)
	}
	defer org.Close()

	artistID, err := org.DB().GetOrCreateArtist("Test Artist")
	if err != nil {
		t.Fatalf("GetOrCreateArtist: %v", err)
	}
	year := 2025
	albumID, err := org.DB().GetOrCreateAlbum(artistID, "Test Album", false, &year)
	if err != nil {
		t.Fatalf("GetOrCreateAlbum: %v", err)
	}

	albumDir := filepath.Join(libDir, "Test Artist", "Test Album")
	if err := os.MkdirAll(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p1 := filepath.Join(albumDir, "01 - Alpha.opus")
	p2 := filepath.Join(albumDir, "02 - Beta.opus")
	l1 := filepath.Join(albumDir, "01 - Alpha.yaml")
	_ = os.WriteFile(p1, []byte("dummy1"), 0o644)
	_ = os.WriteFile(p2, []byte("dummy2"), 0o644)
	_ = os.WriteFile(l1, []byte("lines:\n- time: 1.0\n  text: hi\n"), 0o644)

	tn1, tn2, disc := 1, 2, 1
	dur := 120.0
	relL1 := "Test Artist/Test Album/01 - Alpha.yaml"
	id1, err := org.DB().UpsertTrack(albumID, "Alpha", &tn1, &disc, &dur, "Test Artist/Test Album/01 - Alpha.opus", &relL1)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := org.DB().UpsertTrack(albumID, "Beta", &tn2, &disc, &dur, "Test Artist/Test Album/02 - Beta.opus", nil)
	if err != nil {
		t.Fatal(err)
	}

	updated, err := org.ReorderAlbumTracks(context.Background(), albumID, []TrackOrderItem{
		{ID: id2, TrackNumber: 1},
		{ID: id1, TrackNumber: 2},
	})
	if err != nil {
		t.Fatalf("ReorderAlbumTracks: %v", err)
	}
	if len(updated.Tracks) != 2 {
		t.Fatalf("expected 2 tracks, got %d", len(updated.Tracks))
	}
	if updated.Tracks[0].Title != "Beta" || updated.Tracks[0].FilePath != "Test Artist/Test Album/01 - Beta.opus" {
		t.Fatalf("unexpected first track after reorder: %+v", updated.Tracks[0])
	}
	if updated.Tracks[1].Title != "Alpha" || updated.Tracks[1].FilePath != "Test Artist/Test Album/02 - Alpha.opus" {
		t.Fatalf("unexpected second track after reorder: %+v", updated.Tracks[1])
	}
	if updated.Tracks[1].LyricsPath == nil || *updated.Tracks[1].LyricsPath != "Test Artist/Test Album/02 - Alpha.yaml" {
		t.Fatalf("lyrics path should follow reordered track, got %v", updated.Tracks[1].LyricsPath)
	}
	if _, err := os.Stat(filepath.Join(albumDir, "02 - Alpha.yaml")); err != nil {
		t.Fatalf("renamed lyrics file missing on disk: %v", err)
	}
}
