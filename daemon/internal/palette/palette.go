package palette

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"sync"

	"github.com/ceca/daemon/internal/db"
	_ "golang.org/x/image/webp"
)

type cacheEntry struct {
	modTime int64
	accent  *db.AlbumAccent
}

// Extractor computes vibrant/muted album-art accent pairs matching Android's AlbumPalette.kt,
// cached by cover path + file mtime.
type Extractor struct {
	mu    sync.RWMutex
	cache map[string]cacheEntry
}

func NewExtractor() *Extractor {
	return &Extractor{
		cache: make(map[string]cacheEntry),
	}
}

func (e *Extractor) Invalidate(coverAbsPath string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.cache, coverAbsPath)
}

func (e *Extractor) Extract(coverAbsPath string) *db.AlbumAccent {
	if coverAbsPath == "" {
		return nil
	}
	info, err := os.Stat(coverAbsPath)
	if err != nil || info.IsDir() {
		return nil
	}
	mtime := info.ModTime().UnixNano()

	e.mu.RLock()
	if entry, ok := e.cache[coverAbsPath]; ok && entry.modTime == mtime {
		e.mu.RUnlock()
		return entry.accent
	}
	e.mu.RUnlock()

	accent := computeAccent(coverAbsPath)

	e.mu.Lock()
	e.cache[coverAbsPath] = cacheEntry{modTime: mtime, accent: accent}
	e.mu.Unlock()
	return accent
}

type bucket struct {
	rSum, gSum, bSum float64
	count            int
	satSum           float64
	lumSum           float64
}

func computeAccent(path string) *db.AlbumAccent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}

	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}

	stepX := max(1, w/48)
	stepY := max(1, h/48)

	// Quantize into 5-bit per channel RGB buckets (like Android Palette's color quantization)
	buckets := make(map[int]*bucket, 256)
	totalPixels := 0

	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x8000 {
				continue
			}
			r := float64(r16>>8) / 255.0
			g := float64(g16>>8) / 255.0
			b := float64(b16>>8) / 255.0
			_, s, l := rgbToHSL(r, g, b)

			// Skip near-pure black/white noise
			if l < 0.06 || l > 0.94 {
				continue
			}

			key := (int(r*15) << 8) | (int(g*15) << 4) | int(b*15)
			bk, ok := buckets[key]
			if !ok {
				bk = &bucket{}
				buckets[key] = bk
			}
			bk.rSum += r
			bk.gSum += g
			bk.bSum += b
			bk.satSum += s
			bk.lumSum += l
			bk.count++
			totalPixels++
		}
	}

	if totalPixels == 0 || len(buckets) == 0 {
		return nil
	}

	var bestVibrant, bestMuted, bestDominant *bucket
	bestVibrantScore := -1.0
	bestMutedScore := -1.0
	bestDomCount := -1

	for _, bk := range buckets {
		pop := float64(bk.count) / float64(totalPixels)
		avgS := bk.satSum / float64(bk.count)
		avgL := bk.lumSum / float64(bk.count)

		if bk.count > bestDomCount {
			bestDomCount = bk.count
			bestDominant = bk
		}

		// Vibrant swatch score (high saturation, mid lightness)
		if avgS >= 0.30 && avgL >= 0.22 && avgL <= 0.78 {
			satScore := 1.0 - math.Abs(avgS-0.75)
			lumScore := 1.0 - math.Abs(avgL-0.50)
			score := satScore*0.50 + lumScore*0.30 + math.Min(pop*4.0, 1.0)*0.20
			if score > bestVibrantScore {
				bestVibrantScore = score
				bestVibrant = bk
			}
		}

		// Muted swatch score
		if avgS >= 0.12 && avgS <= 0.55 && avgL >= 0.18 && avgL <= 0.72 {
			satScore := 1.0 - math.Abs(avgS-0.30)
			lumScore := 1.0 - math.Abs(avgL-0.42)
			score := satScore*0.40 + lumScore*0.35 + math.Min(pop*5.0, 1.0)*0.25
			if score > bestMutedScore {
				bestMutedScore = score
				bestMuted = bk
			}
		}
	}

	primary := bestVibrant
	if primary == nil {
		primary = bestMuted
	}
	if primary == nil {
		primary = bestDominant
	}
	if primary == nil {
		return nil
	}

	secondary := bestMuted
	if secondary == nil {
		secondary = bestDominant
	}
	if secondary == nil {
		secondary = primary
	}

	return &db.AlbumAccent{
		Seed:      bucketHex(primary),
		Secondary: bucketHex(secondary),
	}
}

func bucketHex(bk *bucket) string {
	r := clampByte(math.Round((bk.rSum / float64(bk.count)) * 255.0))
	g := clampByte(math.Round((bk.gSum / float64(bk.count)) * 255.0))
	b := clampByte(math.Round((bk.bSum / float64(bk.count)) * 255.0))
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	l = (maxC + minC) / 2.0
	if maxC == minC {
		return 0, 0, l
	}
	d := maxC - minC
	if l > 0.5 {
		s = d / (2.0 - maxC - minC)
	} else {
		s = d / (maxC + minC)
	}
	switch maxC {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	case b:
		h = (r-g)/d + 4
	}
	h /= 6.0
	return h, s, l
}
