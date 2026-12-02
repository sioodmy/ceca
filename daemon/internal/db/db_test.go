package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDatabaseSchemaAndVerifySafetyGuard(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "ceca.db")

	d, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	aid, err := d.GetOrCreateArtist("Daft Punk")
	if err != nil {
		t.Fatal(err)
	}
	y := 2001
	alid, err := d.GetOrCreateAlbum(aid, "Discovery", false, &y)
	if err != nil {
		t.Fatal(err)
	}
	tn, dn := 1, 1
	dur := 320.5
	_, err = d.UpsertTrack(alid, "One More Time", &tn, &dn, &dur, "Daft Punk/Discovery/01 - One More Time.opus", nil)
	if err != nil {
		t.Fatal(err)
	}

	// Safety guard: when ZERO tracks exist on disk (e.g. unmounted drive), VerifyFiles must NOT wipe DB!
	removed, err := d.VerifyFiles(dir)
	if err != nil {
		t.Fatalf("VerifyFiles: %v", err)
	}
	if removed != 0 {
		t.Fatalf("expected 0 removed when drive appears unmounted, got %d", removed)
	}

	// Create track 1 on disk + add a second missing track -> VerifyFiles removes ONLY the missing track
	full1 := filepath.Join(dir, "Daft Punk", "Discovery", "01 - One More Time.opus")
	_ = os.MkdirAll(filepath.Dir(full1), 0o755)
	_ = os.WriteFile(full1, []byte("opus"), 0o644)

	tn2 := 2
	_, err = d.UpsertTrack(alid, "Aerodynamic", &tn2, &dn, &dur, "Daft Punk/Discovery/02 - Aerodynamic.opus", nil)
	if err != nil {
		t.Fatal(err)
	}

	removed, err = d.VerifyFiles(dir)
	if err != nil {
		t.Fatalf("VerifyFiles 2: %v", err)
	}
	if removed != 1 {
		t.Fatalf("expected 1 missing track removed, got %d", removed)
	}

	stats, err := d.GetStats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalArtists != 1 || stats.TotalAlbums != 1 || stats.TotalTracks != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}
