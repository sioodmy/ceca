package organizer

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ceca/daemon/internal/media"
	"github.com/ceca/daemon/internal/palette"
)

func TestEndToEndOpusTranscodeSinglesAndTagEditing(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH; run inside nix develop to execute integration test")
	}

	ctx := context.Background()
	libDir := t.TempDir()
	srcDir := t.TempDir()

	// Generate a tiny real 1-second sine wave FLAC with cover.jpg in srcDir
	flacAlbumPath := filepath.Join(srcDir, "track1.flac")
	cmd := exec.CommandContext(
		ctx, "ffmpeg", "-y", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-metadata", "title=Życie jest za krótkie",
		"-metadata", "artist=Fagata; Josef Bratan",
		"-metadata", "album=DEKADENTKA",
		"-metadata", "track=1",
		"-metadata", "date=2026",
		flacAlbumPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate test flac: %v (%s)", err, string(out))
	}

	// Generate a real cover.jpg in srcDir
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 190, G: 72, B: 230, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "cover.jpg"), jpgBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	// Generate a single release track ("WOW - Single")
	flacSinglePath := filepath.Join(srcDir, "single1.flac")
	cmd2 := exec.CommandContext(
		ctx, "ffmpeg", "-y", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=523:duration=1",
		"-metadata", "title=WOW",
		"-metadata", "artist=Fagata",
		"-metadata", "album=WOW - Single",
		"-metadata", "date=2025",
		flacSinglePath,
	)
	if out, err := cmd2.CombinedOutput(); err != nil {
		t.Fatalf("generate single flac: %v (%s)", err, string(out))
	}

	org, err := New(libDir, 128, false, palette.NewExtractor())
	if err != nil {
		t.Fatalf("New organizer: %v", err)
	}
	defer org.Close()

	if err := org.ProcessFile(ctx, flacAlbumPath); err != nil {
		t.Fatalf("ProcessFile album track: %v", err)
	}
	if err := org.ProcessFile(ctx, flacSinglePath); err != nil {
		t.Fatalf("ProcessFile single track: %v", err)
	}

	albums, err := org.DB().GetAllAlbumsWithTracks()
	if err != nil {
		t.Fatal(err)
	}
	albums = org.EnrichAlbumsWithAccents(albums)
	if len(albums) != 2 {
		t.Fatalf("expected 2 albums (DEKADENTKA + Fagata Singles), got %d", len(albums))
	}

	var normalAlbum, singlesAlbum *int64
	var singleTrackID int64
	for _, a := range albums {
		if a.Album.ArtistName != "Fagata" {
			t.Fatalf("expected primary artist Fagata, got %q", a.Album.ArtistName)
		}
		if a.Album.CoverPath == nil {
			t.Fatalf("expected cover.jpg saved for %q", a.Album.Title)
		}
		if a.Album.Accent == nil || a.Album.Accent.Seed == "" {
			t.Fatalf("expected extracted album palette for %q", a.Album.Title)
		}
		if a.Album.IsSingles {
			id := a.Album.ID
			singlesAlbum = &id
			if a.Album.Title != "Fagata Singles" {
				t.Fatalf("expected 'Fagata Singles', got %q", a.Album.Title)
			}
			singleTrackID = a.Tracks[0].ID
			// Verify Opus Vorbis comment has ALBUM=Singles
			opusAbs := filepath.Join(libDir, filepath.FromSlash(a.Tracks[0].FilePath))
			m, err := media.ReadMetadata(ctx, opusAbs)
			if err != nil {
				t.Fatalf("read transcoded single metadata: %v", err)
			}
			if m.Album != "Singles" {
				t.Fatalf("expected Opus ALBUM tag 'Singles', got %q", m.Album)
			}
		} else {
			id := a.Album.ID
			normalAlbum = &id
			if a.Album.Title != "DEKADENTKA" {
				t.Fatalf("expected 'DEKADENTKA', got %q", a.Album.Title)
			}
		}
	}
	if normalAlbum == nil || singlesAlbum == nil {
		t.Fatalf("expected both normal and singles album")
	}

	// Test converting the single track into a real album track & editing its title
	newTitle := "WOW (Album Mix)"
	newAlbum := "DEKADENTKA"
	notSingle := false
	newTN := 2
	updated, err := org.UpdateTrackFullMetadata(ctx, singleTrackID, TrackUpdate{
		Title:       &newTitle,
		Album:       &newAlbum,
		IsSingle:    &notSingle,
		TrackNumber: &newTN,
	})
	if err != nil {
		t.Fatalf("UpdateTrackFullMetadata: %v", err)
	}
	if updated.IsSingles || updated.AlbumTitle != "DEKADENTKA" || updated.Title != newTitle {
		t.Fatalf("unexpected updated track: %+v", updated)
	}
	if _, err := os.Stat(filepath.Join(libDir, filepath.FromSlash(updated.FilePath))); err != nil {
		t.Fatalf("moved opus track missing on disk: %v", err)
	}

	// Verify DB rebuild reproduces exact structure from disk
	_ = org.Close()
	_ = os.Remove(filepath.Join(libDir, "ceca.db"))
	org2, err := New(libDir, 128, false, palette.NewExtractor())
	if err != nil {
		t.Fatalf("Reopen/rebuild organizer: %v", err)
	}
	defer org2.Close()

	rebuilt, err := org2.DB().GetAllAlbumsWithTracks()
	if err != nil {
		t.Fatal(err)
	}
	if len(rebuilt) != 1 || len(rebuilt[0].Tracks) != 2 {
		t.Fatalf("expected 1 album with 2 tracks after rebuild, got %+v", rebuilt)
	}
}
