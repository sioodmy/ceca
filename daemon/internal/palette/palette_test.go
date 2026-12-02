package palette

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractVibrantAlbumAccent(t *testing.T) {
	dir := t.TempDir()
	coverPath := filepath.Join(dir, "cover.jpg")

	img := image.NewRGBA(image.Rect(0, 0, 80, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 80; x++ {
			img.Set(x, y, color.RGBA{R: 168, G: 76, B: 235, A: 255})
		}
	}
	f, err := os.Create(coverPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	ext := NewExtractor()
	accent := ext.Extract(coverPath)
	if accent == nil {
		t.Fatalf("expected non-nil album accent")
	}
	if !strings.HasPrefix(accent.Seed, "#") || len(accent.Seed) != 7 {
		t.Fatalf("expected #RRGGBB seed, got %q", accent.Seed)
	}
	// Cache hit should return same values
	accent2 := ext.Extract(coverPath)
	if accent2 == nil || accent2.Seed != accent.Seed {
		t.Fatalf("expected cached accent %v, got %v", accent, accent2)
	}
}
