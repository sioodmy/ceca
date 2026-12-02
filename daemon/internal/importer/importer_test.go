package importer

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractZipSafeBlocksZipSlip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "album.zip")
	destDir := filepath.Join(dir, "out")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	w1, _ := zw.Create("Album/01 - Track.flac")
	_, _ = w1.Write([]byte("fake-flac"))
	w2, _ := zw.Create("Album/cover.jpg")
	_, _ = w2.Write([]byte("fake-jpg"))
	w3, _ := zw.Create("../../evil.flac")
	_, _ = w3.Write([]byte("zip-slip"))
	_ = zw.Close()
	_ = f.Close()

	n, err := ExtractZipSafe(zipPath, destDir)
	if err != nil {
		t.Fatalf("ExtractZipSafe failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 audio file extracted, got %d", n)
	}
	if _, err := os.Stat(filepath.Join(destDir, "Album", "01 - Track.flac")); err != nil {
		t.Fatalf("expected extracted audio file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "Album", "cover.jpg")); err != nil {
		t.Fatalf("expected extracted cover file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "evil.flac")); err == nil {
		t.Fatalf("zip-slip file must not be extracted outside destDir")
	}
}
