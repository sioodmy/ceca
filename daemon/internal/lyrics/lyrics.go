package lyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

type Line struct {
	Time            float64 `json:"time" yaml:"time"`
	Text            string  `json:"text" yaml:"text"`
	Transliteration string  `json:"transliteration,omitempty" yaml:"-"`
}

type SyncedLyrics struct {
	Lines []Line `json:"lines" yaml:"lines"`
}

type LrclibCandidate struct {
	ID            int64    `json:"id"`
	TrackName     string   `json:"track_name"`
	ArtistName    string   `json:"artist_name"`
	AlbumName     string   `json:"album_name"`
	Duration      float64  `json:"duration"`
	Instrumental  bool     `json:"instrumental"`
	HasSynced     bool     `json:"has_synced"`
	HasPlain      bool     `json:"has_plain"`
	SyncedLines   []Line   `json:"synced_lines,omitempty"`
	PlainLines    []string `json:"plain_lines,omitempty"`
	DurationDelta *float64 `json:"duration_delta,omitempty"`
}

type lrclibAPIItem struct {
	ID           int64   `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	AlbumName    string  `json:"albumName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
}

var (
	lrcTagRegex = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2}(?:[.,]\d{1,3})?)]`)
	httpClient  = &http.Client{Timeout: 12 * time.Second}
)

const userAgent = "ceca/2.0.0 (https://github.com/sioodmy/ceca)"

// SanitizeText replaces raw ASCII double quotes with typographic right quotes
// matching Ceca's existing convention so YAML stays clean and readable.
func SanitizeText(text string) string {
	return strings.ReplaceAll(text, `"`, `”`)
}

// Parse parses Ceca YAML (including legacy `11.52s` suffix) or LRC text.
func Parse(raw string) SyncedLyrics {
	trimmed := strings.TrimSpace(strings.TrimPrefix(raw, "\uFEFF"))
	if trimmed == "" {
		return SyncedLyrics{Lines: []Line{}}
	}
	if !strings.HasPrefix(trimmed, "lines:") && lrcTagRegex.MatchString(trimmed) {
		return ParseLRC(trimmed)
	}
	return ParseYAML(trimmed)
}

type yamlLineRaw struct {
	Time any    `yaml:"time"`
	Text string `yaml:"text"`
}

type yamlDocRaw struct {
	Lines []yamlLineRaw `yaml:"lines"`
}

func ParseYAML(content string) SyncedLyrics {
	var doc yamlDocRaw
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return SyncedLyrics{Lines: []Line{}}
	}
	lines := make([]Line, 0, len(doc.Lines))
	for _, item := range doc.Lines {
		t, ok := parseAnyTime(item.Time)
		if !ok {
			continue
		}
		if t < 0 {
			t = 0
		}
		clean := strings.TrimSpace(item.Text)
		lines = append(lines, Line{
			Time:            round2(t),
			Text:            clean,
			Transliteration: TransliterateIfCyrillic(clean),
		})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		return lines[i].Time < lines[j].Time
	})
	return SyncedLyrics{Lines: lines}
}

func parseAnyTime(v any) (float64, bool) {
	switch val := v.(type) {
	case float64:
		return val, true
	case int:
		return float64(val), true
	case int64:
		return float64(val), true
	case uint64:
		return float64(val), true
	case string:
		return ParseTimeString(val)
	default:
		if v == nil {
			return 0, false
		}
		return ParseTimeString(fmt.Sprint(v))
	}
}

func ParseTimeString(s string) (float64, bool) {
	cleaned := strings.TrimSpace(s)
	cleaned = strings.TrimSuffix(cleaned, "s")
	cleaned = strings.TrimSuffix(cleaned, "S")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return 0, false
	}
	if strings.Contains(cleaned, ":") {
		parts := strings.Split(cleaned, ":")
		if len(parts) == 2 {
			m, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			sec, err2 := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(parts[1]), ",", "."), 64)
			if err1 == nil && err2 == nil {
				return m*60.0 + sec, true
			}
		}
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(cleaned, ",", "."), 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func ParseLRC(content string) SyncedLyrics {
	lines := make([]Line, 0)
	for _, rawLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		matches := lrcTagRegex.FindAllStringSubmatchIndex(line, -1)
		if len(matches) == 0 {
			continue
		}
		lastEnd := matches[len(matches)-1][1]
		text := strings.TrimSpace(line[lastEnd:])
		translit := TransliterateIfCyrillic(text)
		for _, m := range matches {
			minStr := line[m[2]:m[3]]
			secStr := strings.ReplaceAll(line[m[4]:m[5]], ",", ".")
			mins, err1 := strconv.ParseFloat(minStr, 64)
			secs, err2 := strconv.ParseFloat(secStr, 64)
			if err1 != nil || err2 != nil {
				continue
			}
			t := mins*60.0 + secs
			if t < 0 {
				t = 0
			}
			lines = append(lines, Line{
				Time:            round2(t),
				Text:            text,
				Transliteration: translit,
			})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool {
		return lines[i].Time < lines[j].Time
	})
	return SyncedLyrics{Lines: lines}
}

func FormatLRC(l SyncedLyrics) string {
	var b strings.Builder
	for _, line := range l.Lines {
		t := math.Max(0, line.Time)
		mins := int(t / 60)
		secs := t - float64(mins*60)
		fmt.Fprintf(&b, "[%02d:%05.2f] %s\n", mins, secs, line.Text)
	}
	return b.String()
}

// Save writes Ceca's canonical YAML format (`lines:\n- time: 11.52\n  text: ...`)
// guaranteed compatible with Android's LyricsParser.kt.
func Save(l SyncedLyrics, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	sorted := make([]Line, len(l.Lines))
	for i, line := range l.Lines {
		t := math.Max(0, line.Time)
		sorted[i] = Line{
			Time: round2(t),
			Text: SanitizeText(strings.TrimSpace(line.Text)),
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Time < sorted[j].Time
	})

	type outLine struct {
		Time float64 `yaml:"time"`
		Text string  `yaml:"text"`
	}
	type outDoc struct {
		Lines []outLine `yaml:"lines"`
	}

	doc := outDoc{Lines: make([]outLine, len(sorted))}
	for i, line := range sorted {
		doc.Lines[i] = outLine{Time: line.Time, Text: line.Text}
	}

	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	_ = enc.Close()

	// Format cleanly matching serde_yaml style (`- time:` at column 0 under `lines:`)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func LoadFile(path string) (SyncedLyrics, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SyncedLyrics{}, err
	}
	return Parse(string(data)), nil
}

// ResolveExistingPath finds an existing lyrics file for a track matching Ceca's conventions
// (explicit lyrics_path, <stem>.yaml, <dir>/<title>.yaml, <stem>.lrc).
func ResolveExistingPath(libraryDir string, lyricsPath *string, trackFilePath string, trackTitle string) string {
	candidates := make([]string, 0, 4)
	if lyricsPath != nil && strings.TrimSpace(*lyricsPath) != "" {
		candidates = append(candidates, filepath.FromSlash(*lyricsPath))
	}
	normTrack := filepath.FromSlash(trackFilePath)
	ext := filepath.Ext(normTrack)
	stem := strings.TrimSuffix(normTrack, ext)
	dir := filepath.Dir(normTrack)

	candidates = append(candidates, stem+".yaml")
	if dir != "." && dir != "" && trackTitle != "" {
		candidates = append(candidates, filepath.Join(dir, trackTitle+".yaml"))
	}
	candidates = append(candidates, stem+".lrc")

	for _, rel := range candidates {
		full := filepath.Join(libraryDir, rel)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return full
		}
	}
	return ""
}

// FetchBest fetches the best synced lyrics from lrclib.net (exact /api/get first, then /api/search).
func FetchBest(ctx context.Context, artist, title, album string, durationSecs *float64) (*SyncedLyrics, error) {
	candidates, err := SearchLRCLIB(ctx, artist, title, album, durationSecs)
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		if c.HasSynced && len(c.SyncedLines) > 0 {
			return &SyncedLyrics{Lines: c.SyncedLines}, nil
		}
	}
	return nil, nil
}

// SearchLRCLIB queries both /api/get and /api/search on lrclib.net and returns
// deduplicated, ranked candidates so the user can preview and choose the exact match.
func SearchLRCLIB(ctx context.Context, artist, title, album string, durationSecs *float64) ([]LrclibCandidate, error) {
	seen := make(map[int64]bool)
	results := make([]LrclibCandidate, 0, 12)

	addItem := func(item lrclibAPIItem) {
		if item.ID != 0 && seen[item.ID] {
			return
		}
		if item.ID != 0 {
			seen[item.ID] = true
		}
		cand := LrclibCandidate{
			ID:           item.ID,
			TrackName:    item.TrackName,
			ArtistName:   item.ArtistName,
			AlbumName:    item.AlbumName,
			Duration:     item.Duration,
			Instrumental: item.Instrumental,
		}
		if strings.TrimSpace(item.SyncedLyrics) != "" {
			parsed := ParseLRC(item.SyncedLyrics)
			if len(parsed.Lines) > 0 {
				cand.HasSynced = true
				cand.SyncedLines = parsed.Lines
			}
		}
		if strings.TrimSpace(item.PlainLyrics) != "" {
			rawLines := strings.Split(strings.ReplaceAll(item.PlainLyrics, "\r\n", "\n"), "\n")
			plain := make([]string, 0, len(rawLines))
			for _, l := range rawLines {
				plain = append(plain, SanitizeText(strings.TrimSpace(l)))
			}
			cand.HasPlain = true
			cand.PlainLines = plain
		}
		if durationSecs != nil && *durationSecs > 0 && item.Duration > 0 {
			delta := math.Abs(item.Duration - *durationSecs)
			cand.DurationDelta = &delta
		}
		if cand.HasSynced || cand.HasPlain {
			results = append(results, cand)
		}
	}

	// 1. Exact match via /api/get
	if strings.TrimSpace(artist) != "" && strings.TrimSpace(title) != "" {
		q := url.Values{}
		q.Set("artist_name", strings.TrimSpace(artist))
		q.Set("track_name", strings.TrimSpace(title))
		if strings.TrimSpace(album) != "" {
			q.Set("album_name", strings.TrimSpace(album))
		}
		if durationSecs != nil && *durationSecs > 0 {
			q.Set("duration", fmt.Sprintf("%.0f", *durationSecs))
		}
		if item, err := lrclibGet(ctx, "https://lrclib.net/api/get?"+q.Encode()); err == nil && item != nil {
			addItem(*item)
		}
	}

	// 2. Broader search via /api/search (track + artist + optional album)
	searchQueries := make([]url.Values, 0, 2)
	if strings.TrimSpace(title) != "" {
		q1 := url.Values{}
		q1.Set("track_name", strings.TrimSpace(title))
		if strings.TrimSpace(artist) != "" {
			q1.Set("artist_name", strings.TrimSpace(artist))
		}
		if strings.TrimSpace(album) != "" {
			q1.Set("album_name", strings.TrimSpace(album))
		}
		searchQueries = append(searchQueries, q1)

		// Also try without album constraint if album was provided (covers reissues / singles)
		if strings.TrimSpace(album) != "" {
			q2 := url.Values{}
			q2.Set("track_name", strings.TrimSpace(title))
			if strings.TrimSpace(artist) != "" {
				q2.Set("artist_name", strings.TrimSpace(artist))
			}
			searchQueries = append(searchQueries, q2)
		}
	} else if strings.TrimSpace(artist) != "" {
		q := url.Values{}
		q.Set("q", strings.TrimSpace(artist))
		searchQueries = append(searchQueries, q)
	}

	var lastErr error
	for _, q := range searchQueries {
		items, err := lrclibSearch(ctx, "https://lrclib.net/api/search?"+q.Encode())
		if err != nil {
			lastErr = err
			continue
		}
		for _, item := range items {
			addItem(item)
		}
		if len(results) >= 12 {
			break
		}
	}

	if len(results) == 0 && lastErr != nil {
		return nil, lastErr
	}

	// Rank: synced first, then smallest duration delta
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].HasSynced != results[j].HasSynced {
			return results[i].HasSynced
		}
		di := 1e9
		dj := 1e9
		if results[i].DurationDelta != nil {
			di = *results[i].DurationDelta
		}
		if results[j].DurationDelta != nil {
			dj = *results[j].DurationDelta
		}
		return di < dj
	})

	return results, nil
}

func lrclibGet(ctx context.Context, endpoint string) (*lrclibAPIItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var item lrclibAPIItem
	if err := json.NewDecoder(resp.Body).Decode(&item); err != nil {
		return nil, err
	}
	return &item, nil
}

func lrclibSearch(ctx context.Context, endpoint string) ([]lrclibAPIItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lrclib status %d", resp.StatusCode)
	}
	var items []lrclibAPIItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, err
	}
	return items, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// --- Cyrillic -> Latin Transliterator (1:1 port of Android CyrillicTransliterator.kt) ---

var (
	iotatingPredecessors = map[rune]bool{
		'а': true, 'е': true, 'ё': true, 'и': true, 'й': true,
		'о': true, 'у': true, 'ы': true, 'э': true, 'ю': true,
		'я': true, 'ь': true, 'ъ': true, 'і': true, 'ї': true, 'є': true,
	}
	hushingConsonants = map[rune]bool{
		'ж': true, 'ч': true, 'ш': true, 'щ': true,
	}
)

func ContainsCyrillic(text string) bool {
	for _, ch := range text {
		if (ch >= '\u0400' && ch <= '\u04FF') || (ch >= '\u0500' && ch <= '\u052F') {
			return true
		}
	}
	return false
}

func TransliterateIfCyrillic(text string) string {
	if strings.TrimSpace(text) == "" || !ContainsCyrillic(text) {
		return ""
	}
	return TransliterateCyrillic(text)
}

func TransliterateCyrillic(text string) string {
	runes := []rune(text)
	var out strings.Builder
	out.Grow(len(text) + len(text)/4)

	for i := 0; i < len(runes); {
		ch := runes[i]
		lower := unicode.ToLower(ch)
		isUpper := ch != lower

		// Clean Russian adjective/noun endings "-ий" / "-ый" -> "iy" / "y"
		if (lower == 'и' || lower == 'ы') && i+1 < len(runes) {
			nextLower := unicode.ToLower(runes[i+1])
			if nextLower == 'й' {
				afterNextIsLetter := i+2 < len(runes) && unicode.IsLetter(runes[i+2])
				if !afterNextIsLetter {
					ending := "y"
					if lower == 'и' {
						ending = "iy"
					}
					out.WriteString(applyCase(ending, isUpper, isAllCapsWord(runes, i)))
					i += 2
					continue
				}
			}
		}

		var prevLower rune
		hasPrev := i > 0
		if hasPrev {
			prevLower = unicode.ToLower(runes[i-1])
		}

		mapped, ok := mapCyrillicRune(lower, hasPrev, prevLower)
		if !ok {
			out.WriteRune(ch)
		} else if mapped != "" {
			out.WriteString(applyCase(mapped, isUpper, isAllCapsWord(runes, i)))
		}
		i++
	}
	return out.String()
}

func mapCyrillicRune(lower rune, hasPrev bool, prevLower rune) (string, bool) {
	switch lower {
	case 'а':
		return "a", true
	case 'б':
		return "b", true
	case 'в':
		return "v", true
	case 'г':
		return "g", true
	case 'д':
		return "d", true
	case 'е':
		if !hasPrev || !unicode.IsLetter(prevLower) || iotatingPredecessors[prevLower] {
			return "ye", true
		}
		return "e", true
	case 'ё':
		if hasPrev && hushingConsonants[prevLower] {
			return "o", true
		}
		return "yo", true
	case 'ж':
		return "zh", true
	case 'з':
		return "z", true
	case 'и':
		return "i", true
	case 'й':
		return "y", true
	case 'к':
		return "k", true
	case 'л':
		return "l", true
	case 'м':
		return "m", true
	case 'н':
		return "n", true
	case 'о':
		return "o", true
	case 'п':
		return "p", true
	case 'р':
		return "r", true
	case 'с':
		return "s", true
	case 'т':
		return "t", true
	case 'у':
		return "u", true
	case 'ф':
		return "f", true
	case 'х':
		return "kh", true
	case 'ц':
		return "ts", true
	case 'ч':
		return "ch", true
	case 'ш':
		return "sh", true
	case 'щ':
		return "shch", true
	case 'ъ':
		return "", true
	case 'ы':
		return "y", true
	case 'ь':
		return "", true
	case 'э':
		return "e", true
	case 'ю':
		return "yu", true
	case 'я':
		return "ya", true
	case 'є':
		return "ye", true
	case 'і':
		return "i", true
	case 'ї':
		return "yi", true
	case 'ґ':
		return "g", true
	case 'ў':
		return "w", true
	default:
		return "", false
	}
}

func isAllCapsWord(runes []rune, index int) bool {
	start := index
	for start > 0 && unicode.IsLetter(runes[start-1]) {
		start--
	}
	end := index
	for end+1 < len(runes) && unicode.IsLetter(runes[end+1]) {
		end++
	}
	letterCount := 0
	for idx := start; idx <= end; idx++ {
		if unicode.IsLetter(runes[idx]) {
			letterCount++
			if !unicode.IsUpper(runes[idx]) {
				return false
			}
		}
	}
	return letterCount >= 2
}

func applyCase(latin string, isUpper bool, allCaps bool) string {
	if !isUpper || latin == "" {
		return latin
	}
	if allCaps {
		return strings.ToUpper(latin)
	}
	r := []rune(latin)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
