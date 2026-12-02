package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

type AudioMeta struct {
	Title        string   `json:"title"`
	Artist       string   `json:"artist"`
	Album        string   `json:"album"`
	AlbumArtist  string   `json:"album_artist"`
	TrackNumber  *int     `json:"track_number"`
	DiscNumber   *int     `json:"disc_number"`
	Year         *int     `json:"year"`
	DurationSecs *float64 `json:"duration_secs"`
	HasCover     bool     `json:"has_cover"`
}

var audioExtensions = map[string]bool{
	".mp3":  true,
	".flac": true,
	".ogg":  true,
	".opus": true,
	".m4a":  true,
	".wav":  true,
	".wma":  true,
	".aac":  true,
	".aiff": true,
	".aif":  true,
	".alac": true,
	".wv":   true,
	".ape":  true,
	".mka":  true,
	".webm": true,
}

func IsAudioFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return audioExtensions[ext]
}

func ffmpegBin() string {
	if v := os.Getenv("CECA_FFMPEG"); v != "" {
		return v
	}
	return "ffmpeg"
}

func ffprobeBin() string {
	if v := os.Getenv("CECA_FFPROBE"); v != "" {
		return v
	}
	return "ffprobe"
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType   string            `json:"codec_type"`
		CodecName   string            `json:"codec_name"`
		Disposition map[string]int    `json:"disposition"`
		Tags        map[string]string `json:"tags"`
	} `json:"streams"`
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

func ReadMetadata(ctx context.Context, path string) (AudioMeta, error) {
	var meta AudioMeta
	cmd := exec.CommandContext(
		ctx,
		ffprobeBin(),
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return meta, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}

	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return meta, fmt.Errorf("parse ffprobe json: %w", err)
	}

	// Merge tags from format and audio streams (Opus puts Vorbis comments on the audio stream!).
	tags := make(map[string]string)
	for k, v := range parsed.Format.Tags {
		tags[strings.ToLower(k)] = strings.TrimSpace(v)
	}
	for _, s := range parsed.Streams {
		if s.CodecType == "audio" {
			for k, v := range s.Tags {
				lk := strings.ToLower(k)
				if _, exists := tags[lk]; !exists || tags[lk] == "" {
					tags[lk] = strings.TrimSpace(v)
				}
			}
		}
		if s.CodecType == "video" {
			if s.Disposition["attached_pic"] == 1 || s.CodecName == "mjpeg" || s.CodecName == "png" {
				meta.HasCover = true
			}
		}
	}

	meta.Title = tags["title"]
	meta.Artist = firstNonEmpty(tags["artist"], tags["author"])
	meta.Album = tags["album"]
	meta.AlbumArtist = firstNonEmpty(tags["album_artist"], tags["albumartist"])

	if tn := parseSlashInt(firstNonEmpty(tags["track"], tags["tracknumber"])); tn != nil {
		meta.TrackNumber = tn
	}
	if dn := parseSlashInt(firstNonEmpty(tags["disc"], tags["discnumber"])); dn != nil {
		meta.DiscNumber = dn
	}
	if y := parseYear(firstNonEmpty(tags["date"], tags["year"], tags["originaldate"])); y != nil {
		meta.Year = y
	}
	if parsed.Format.Duration != "" {
		if d, err := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64); err == nil && d > 0 {
			meta.DurationSecs = &d
		}
	}

	return meta, nil
}

func GetDuration(ctx context.Context, path string) (float64, error) {
	cmd := exec.CommandContext(
		ctx,
		ffprobeBin(),
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
}

// TranscodeToOpus transcodes any supported audio file to Ogg Opus at the requested bitrate (kbps),
// stripping video/cover streams (-vn) and writing clean metadata atomically.
func TranscodeToOpus(ctx context.Context, inputPath, outputPath string, bitrateKbps int, meta *AudioMeta) error {
	if bitrateKbps < 32 || bitrateKbps > 512 {
		bitrateKbps = 128
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return err
	}

	tmpPath := outputPath + ".tmp.opus"
	_ = os.Remove(tmpPath)

	args := []string{
		"-y",
		"-v", "error",
		"-i", inputPath,
		"-vn",
		"-c:a", "libopus",
		"-b:a", fmt.Sprintf("%dk", bitrateKbps),
		"-vbr", "on",
		"-compression_level", "10",
		"-map_metadata", "0",
	}
	if meta != nil {
		args = appendMetadataArgs(args, *meta)
	}
	args = append(args, tmpPath)

	cmd := exec.CommandContext(ctx, ffmpegBin(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("ffmpeg transcode failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	if err := os.Rename(tmpPath, outputPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// WriteMetadata writes metadata tags to an existing audio file losslessly (stream copy, no re-encoding)
// using an atomic temp file rename. Works cleanly on .opus, .flac, .mp3, .m4a, .ogg.
func WriteMetadata(ctx context.Context, path string, meta AudioMeta) error {
	ext := filepath.Ext(path)
	if ext == "" {
		ext = ".opus"
	}
	tmpPath := strings.TrimSuffix(path, ext) + ".ceca_tag_tmp" + ext
	_ = os.Remove(tmpPath)

	args := []string{
		"-y",
		"-v", "error",
		"-i", path,
		"-map", "0",
		"-c", "copy",
		"-map_metadata", "0",
	}
	args = appendMetadataArgs(args, meta)
	args = append(args, tmpPath)

	cmd := exec.CommandContext(ctx, ffmpegBin(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("ffmpeg write metadata failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func appendMetadataArgs(args []string, meta AudioMeta) []string {
	// For Ogg/Opus ffmpeg writes Vorbis comments onto the audio stream (:s:a:0) as well as format metadata.
	setTag := func(k, v string) {
		args = append(args, "-metadata", k+"="+v, "-metadata:s:a:0", k+"="+v)
	}
	if meta.Title != "" {
		setTag("title", meta.Title)
	}
	if meta.Artist != "" {
		setTag("artist", meta.Artist)
	}
	// Always set album explicitly (can be "" to clear album for singles before processing)
	setTag("album", meta.Album)
	if meta.AlbumArtist != "" {
		setTag("album_artist", meta.AlbumArtist)
	}
	if meta.TrackNumber != nil && *meta.TrackNumber > 0 {
		setTag("track", strconv.Itoa(*meta.TrackNumber))
	}
	if meta.DiscNumber != nil && *meta.DiscNumber > 0 {
		setTag("disc", strconv.Itoa(*meta.DiscNumber))
	}
	if meta.Year != nil && *meta.Year > 0 {
		setTag("date", strconv.Itoa(*meta.Year))
	}
	return args
}

// ExtractWaveformPeaks downsamples any audio file to 4kHz mono s16le via ffmpeg
// and computes normalized [0..1] amplitude peaks for fast, low-RAM waveform rendering.
func ExtractWaveformPeaks(ctx context.Context, audioPath string, buckets int) ([]float64, error) {
	if buckets <= 0 || buckets > 1000 {
		buckets = 280
	}
	cmd := exec.CommandContext(
		ctx,
		ffmpegBin(),
		"-v", "error",
		"-i", audioPath,
		"-vn",
		"-ac", "1",
		"-ar", "4000",
		"-f", "s16le",
		"pipe:1",
	)
	raw, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	sampleCount := len(raw) / 2
	if sampleCount == 0 {
		return nil, errors.New("no audio samples")
	}

	peaks := make([]float64, buckets)
	maxPeak := 0.001
	for i := 0; i < buckets; i++ {
		start := (i * sampleCount) / buckets
		end := ((i + 1) * sampleCount) / buckets
		if end <= start {
			end = start + 1
		}
		if end > sampleCount {
			end = sampleCount
		}
		peak := 0.0
		for s := start; s < end; s++ {
			lo := int16(raw[2*s])
			hi := int16(raw[2*s+1])
			val := int16(uint16(lo)&0xff | (uint16(hi) << 8))
			amp := float64(val)
			if amp < 0 {
				amp = -amp
			}
			if amp > peak {
				peak = amp
			}
		}
		peaks[i] = peak
		if peak > maxPeak {
			maxPeak = peak
		}
	}
	for i := range peaks {
		peaks[i] = peaks[i] / maxPeak
	}
	return peaks, nil
}

// ExtractCover extracts embedded artwork bytes from an audio file using ffmpeg.
func ExtractCover(ctx context.Context, audioPath string) ([]byte, error) {
	cmd := exec.CommandContext(
		ctx,
		ffmpegBin(),
		"-v", "error",
		"-i", audioPath,
		"-an",
		"-vframes", "1",
		"-f", "image2pipe",
		"-vcodec", "mjpeg",
		"pipe:1",
	)
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return nil, errors.New("no embedded cover found")
	}
	return out, nil
}

// SaveCover decodes any supported image format (JPEG/PNG/WebP/GIF/BMP) and saves it
// as a clean RGB JPEG quality 90 at outputPath.
func SaveCover(imageData []byte, outputPath string) error {
	img, _, err := image.Decode(bytes.NewReader(imageData))
	if err != nil {
		return fmt.Errorf("decode cover image: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return err
	}
	tmpPath := outputPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, outputPath)
}

func FindCoverInDir(dir string) string {
	names := []string{
		"cover.jpg", "cover.jpeg", "cover.png", "cover.webp",
		"folder.jpg", "folder.jpeg", "folder.png", "folder.webp",
		"front.jpg", "front.jpeg", "front.png", "front.webp",
		"album.jpg", "album.png",
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	byLower := make(map[string]string, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			byLower[strings.ToLower(e.Name())] = filepath.Join(dir, e.Name())
		}
	}
	for _, name := range names {
		if full, ok := byLower[name]; ok {
			return full
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseSlashInt(raw string) *int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if idx := strings.Index(raw, "/"); idx >= 0 {
		raw = raw[:idx]
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return nil
	}
	return &n
}

func parseYear(raw string) *int {
	raw = strings.TrimSpace(raw)
	if len(raw) < 4 {
		return nil
	}
	// Handle YYYY, YYYY-MM-DD, YYYY/MM/DD
	n, err := strconv.Atoi(raw[:4])
	if err != nil || n < 1000 || n > 2999 {
		return nil
	}
	return &n
}
