package lyrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveAndLoadCecaYAMLFormat(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "test.yaml")

	in := SyncedLyrics{
		Lines: []Line{
			{Time: 11.524, Text: `Hello "world": test`},
			{Time: 0.0, Text: "Intro"},
			{Time: 25.1, Text: "Группа крови на рукаве"},
		},
	}

	if err := Save(in, p); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	rawBytes, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	raw := string(rawBytes)
	if strings.Contains(raw, "11.52s") {
		t.Fatalf("YAML must not contain 's' suffix: %s", raw)
	}
	if !strings.Contains(raw, "11.52") {
		t.Fatalf("YAML missing rounded time 11.52: %s", raw)
	}
	if strings.Contains(raw, `Hello "world"`) {
		t.Fatalf("ASCII double quotes should be sanitized to typographic quote: %s", raw)
	}

	loaded, err := LoadFile(p)
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}
	if len(loaded.Lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(loaded.Lines))
	}
	if loaded.Lines[0].Time != 0 || loaded.Lines[0].Text != "Intro" {
		t.Fatalf("expected sorted first line Intro@0, got %+v", loaded.Lines[0])
	}
	if loaded.Lines[1].Time != 11.52 || loaded.Lines[1].Text != `Hello ”world”: test` {
		t.Fatalf("unexpected line 1: %+v", loaded.Lines[1])
	}
	if loaded.Lines[2].Transliteration == "" {
		t.Fatalf("expected Cyrillic transliteration for line 2, got empty")
	}
}

func TestParseLegacySuffixAndLRC(t *testing.T) {
	legacy := "lines:\n- time: 11.52s\n  text: Legacy line\n- time: '01:02.50'\n  text: Minute line\n"
	parsed := Parse(legacy)
	if len(parsed.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(parsed.Lines))
	}
	if parsed.Lines[0].Time != 11.52 {
		t.Fatalf("expected 11.52, got %v", parsed.Lines[0].Time)
	}
	if parsed.Lines[1].Time != 62.5 {
		t.Fatalf("expected 62.5, got %v", parsed.Lines[1].Time)
	}

	lrc := "[00:10.88] First\n[01:05.20][02:10.00] Chorus\n"
	parsedLRC := Parse(lrc)
	if len(parsedLRC.Lines) != 3 {
		t.Fatalf("expected 3 lines from LRC multi-tag, got %d", len(parsedLRC.Lines))
	}
	if parsedLRC.Lines[2].Time != 130.0 || parsedLRC.Lines[2].Text != "Chorus" {
		t.Fatalf("unexpected LRC line 2: %+v", parsedLRC.Lines[2])
	}
}

func TestCyrillicTransliterator(t *testing.T) {
	if got := TransliterateIfCyrillic("Plain English"); got != "" {
		t.Fatalf("expected empty transliteration for Latin, got %q", got)
	}
	got := TransliterateCyrillic("Звезда по имени Солнце")
	if got != "Zvezda po imeni Solntse" {
		t.Fatalf("unexpected transliteration: %q", got)
	}
	if got2 := TransliterateCyrillic("Если"); got2 != "Yesli" {
		t.Fatalf("expected Yesli, got %q", got2)
	}
}
