import type { AlbumAccent, AlbumWithTracks, LyricsLine, SearchResults, Track } from "../types";

// --- TimeFormatters (1:1 port of Android TimeFormatters.kt) ---

export function formatTrackTimeMs(ms: number): string {
  const safe = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(safe / 3600);
  const mins = Math.floor((safe % 3600) / 60);
  const secs = safe % 60;
  if (hours > 0) {
    return `${hours}:${String(mins).padStart(2, "0")}:${String(secs).padStart(2, "0")}`;
  }
  return `${mins}:${String(secs).padStart(2, "0")}`;
}

export function formatTrackTimeSecs(secs: number | null | undefined): string {
  if (secs == null || !Number.isFinite(secs) || secs <= 0) return "–:––";
  return formatTrackTimeMs(Math.round(secs * 1000));
}

export function formatLyricTimestamp(secs: number): string {
  const s = Math.max(0, secs);
  const mins = Math.floor(s / 60);
  const rem = s - mins * 60;
  const whole = Math.floor(rem);
  const cs = Math.round((rem - whole) * 100);
  if (cs >= 100) {
    return `${String(mins).padStart(2, "0")}:${String(whole + 1).padStart(2, "0")}.00`;
  }
  return `${String(mins).padStart(2, "0")}:${String(whole).padStart(2, "0")}.${String(cs).padStart(2, "0")}`;
}

export function parseLyricTimestamp(raw: string): number | null {
  const cleaned = raw.trim().replace(/[sS]$/, "").trim();
  if (!cleaned) return null;
  if (cleaned.includes(":")) {
    const parts = cleaned.split(":");
    if (parts.length !== 2) return null;
    const m = Number(parts[0]);
    const s = Number(parts[1].replace(",", "."));
    if (!Number.isFinite(m) || !Number.isFinite(s)) return null;
    return Math.max(0, Math.round((m * 60 + s) * 100) / 100);
  }
  const n = Number(cleaned.replace(",", "."));
  if (!Number.isFinite(n)) return null;
  return Math.max(0, Math.round(n * 100) / 100);
}

export function formatAlbumDuration(totalSecs: number): string {
  const totalMins = Math.max(1, Math.round(totalSecs / 60));
  const hours = Math.floor(totalMins / 60);
  const mins = totalMins % 60;
  return hours > 0 ? `${hours} godz. ${mins} min` : `${mins} min`;
}

export function formatTrackCountPl(count: number): string {
  const mod10 = count % 10;
  const mod100 = count % 100;
  if (count === 1) return "1 utwór";
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${count} utwory`;
  return `${count} utworów`;
}

export function formatAlbumCountPl(count: number): string {
  const mod10 = count % 10;
  const mod100 = count % 100;
  if (count === 1) return "1 album";
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `${count} albumy`;
  return `${count} albumów`;
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

// --- AlbumPalette tint math (1:1 port of Android AlbumPalette.kt) ---

interface RGB {
  r: number;
  g: number;
  b: number;
}

function parseHex(hex: string): RGB | null {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return null;
  const v = parseInt(m[1], 16);
  return { r: (v >> 16) & 255, g: (v >> 8) & 255, b: v & 255 };
}

function rgbToHex(c: RGB): string {
  const toHex = (n: number) => Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, "0");
  return `#${toHex(c.r)}${toHex(c.g)}${toHex(c.b)}`;
}

function lerpRGB(a: RGB, b: RGB, t: number): RGB {
  return {
    r: a.r + (b.r - a.r) * t,
    g: a.g + (b.g - a.g) * t,
    b: a.b + (b.b - a.b) * t,
  };
}

function luminance(c: RGB): number {
  const lin = (v: number) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * lin(c.r) + 0.7152 * lin(c.g) + 0.0722 * lin(c.b);
}

export interface ResolvedAlbumPalette {
  surfaceTint: string;
  containerTint: string;
  accentText: string;
}

export function resolveAlbumPalette(accent: AlbumAccent | null | undefined, isDark: boolean): ResolvedAlbumPalette {
  const baseSurface = isDark ? { r: 16, g: 15, b: 20 } : { r: 252, g: 249, b: 254 };
  const baseContainer = isDark ? { r: 49, g: 47, b: 58 } : { r: 228, g: 223, b: 235 };
  const fallbackAccent = isDark ? "#D2BCFF" : "#5D42A6";

  if (!accent?.seed) {
    return {
      surfaceTint: rgbToHex(baseSurface),
      containerTint: rgbToHex(baseContainer),
      accentText: fallbackAccent,
    };
  }
  const seed = parseHex(accent.seed);
  if (!seed) {
    return {
      surfaceTint: rgbToHex(baseSurface),
      containerTint: rgbToHex(baseContainer),
      accentText: fallbackAccent,
    };
  }

  const surfaceTint = rgbToHex(lerpRGB(baseSurface, seed, isDark ? 0.18 : 0.09));
  const containerTint = rgbToHex(lerpRGB(baseContainer, seed, isDark ? 0.24 : 0.14));
  const lum = luminance(seed);
  const accentText = isDark
    ? rgbToHex(lerpRGB(seed, { r: 255, g: 255, b: 255 }, lum < 0.35 ? 0.52 : 0.25))
    : rgbToHex(lum > 0.35 ? lerpRGB(seed, { r: 0, g: 0, b: 0 }, 0.45) : seed);

  return { surfaceTint, containerTint, accentText };
}

// --- SearchMatcher (1:1 port of Android SearchMatcher.kt) ---

export function normalizeSearchText(text: string): string {
  return text
    .toLowerCase()
    .replaceAll("ł", "l")
    .replaceAll("ё", "е")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .trim();
}

export function searchLibrary(query: string, albums: AlbumWithTracks[]): SearchResults {
  const clean = query.trim();
  if (!clean) return { query: "", albums: [], tracks: [] };
  const tokens = normalizeSearchText(clean).split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return { query: clean, albums: [], tracks: [] };

  const matchedAlbums: { score: number; entry: AlbumWithTracks }[] = [];
  for (const entry of albums) {
    const titleNorm = normalizeSearchText(entry.album.title);
    const artistNorm = normalizeSearchText(entry.album.artist_name);
    const yearStr = entry.album.year ? String(entry.album.year) : "";
    const haystack = `${titleNorm} ${artistNorm} ${yearStr}`;
    if (tokens.every((tok) => haystack.includes(tok))) {
      const score = titleNorm.startsWith(tokens[0])
        ? 3
        : artistNorm.startsWith(tokens[0])
          ? 2
          : titleNorm.includes(tokens[0])
            ? 1
            : 0;
      matchedAlbums.push({ score, entry });
    }
  }
  matchedAlbums.sort(
    (a, b) => b.score - a.score || a.entry.album.title.localeCompare(b.entry.album.title),
  );

  const matchedTracks: { score: number; track: Track }[] = [];
  for (const entry of albums) {
    for (const track of entry.tracks) {
      const titleNorm = normalizeSearchText(track.title);
      const artistNorm = normalizeSearchText(track.artist_name);
      const albumNorm = normalizeSearchText(track.album_title);
      const haystack = `${titleNorm} ${artistNorm} ${albumNorm}`;
      if (tokens.every((tok) => haystack.includes(tok))) {
        const score = titleNorm.startsWith(tokens[0])
          ? 4
          : titleNorm.includes(tokens[0])
            ? 3
            : artistNorm.startsWith(tokens[0])
              ? 2
              : 1;
        matchedTracks.push({ score, track });
      }
    }
  }
  matchedTracks.sort(
    (a, b) => b.score - a.score || a.track.title.localeCompare(b.track.title),
  );

  return {
    query: clean,
    albums: matchedAlbums.map((x) => x.entry),
    tracks: matchedTracks.slice(0, 60).map((x) => x.track),
  };
}

// --- Lyrics helpers & Cyrillic Transliterator ---

export function sanitizeLyricText(text: string): string {
  return text.replaceAll('"', "”");
}

export function activeLyricIndexAt(lines: LyricsLine[], positionMs: number): number {
  if (lines.length === 0) return -1;
  const posSec = positionMs / 1000;
  if (posSec < lines[0].time) return -1;
  let lo = 0;
  let hi = lines.length - 1;
  let res = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1;
    if (lines[mid].time <= posSec) {
      res = mid;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }
  return res;
}

const LRC_TAG_RE = /\[(\d{1,3}):(\d{1,2}(?:[.,]\d{1,3})?)]/g;

export function parseRawLyricsImport(raw: string): { lines: LyricsLine[]; hadTimestamps: boolean } {
  const trimmed = raw.trim();
  if (!trimmed) return { lines: [], hadTimestamps: false };
  const timed: LyricsLine[] = [];
  for (const row of trimmed.replace(/\r\n/g, "\n").split("\n")) {
    const line = row.trim();
    if (!line) continue;
    LRC_TAG_RE.lastIndex = 0;
    const matches = Array.from(line.matchAll(LRC_TAG_RE));
    if (matches.length === 0) continue;
    const last = matches[matches.length - 1];
    const text = sanitizeLyricText(line.slice((last.index ?? 0) + last[0].length).trim());
    for (const m of matches) {
      const mins = Number(m[1]);
      const secs = Number(m[2].replace(",", "."));
      if (Number.isFinite(mins) && Number.isFinite(secs)) {
        timed.push({
          time: Math.max(0, Math.round((mins * 60 + secs) * 100) / 100),
          text,
          transliteration: transliterateIfCyrillic(text),
        });
      }
    }
  }
  if (timed.length > 0) {
    timed.sort((a, b) => a.time - b.time);
    return { lines: timed, hadTimestamps: true };
  }

  // Plain untimed lyrics -> load with sequential placeholder times ready for Tap-to-Sync!
  const plain = trimmed
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((l) => sanitizeLyricText(l.trim()))
    .filter((l, idx, arr) => l !== "" || (idx > 0 && arr[idx - 1] !== ""));

  return {
    lines: plain.map((text, idx) => ({
      time: idx * 0.01,
      text,
      transliteration: transliterateIfCyrillic(text),
    })),
    hadTimestamps: false,
  };
}

export function formatAsLRC(lines: LyricsLine[]): string {
  return lines.map((l) => `[${formatLyricTimestamp(l.time)}] ${l.text}`).join("\n");
}

const CYRILLIC_RE = /[\u0400-\u052F]/;
const IOTATING = new Set(["а", "е", "ё", "и", "й", "о", "у", "ы", "э", "ю", "я", "ь", "ъ", "і", "ї", "є"]);
const HUSHING = new Set(["ж", "ч", "ш", "щ"]);

export function transliterateIfCyrillic(text: string): string | undefined {
  if (!text.trim() || !CYRILLIC_RE.test(text)) return undefined;
  const chars = Array.from(text);
  let out = "";

  const isLetter = (c: string) => /\p{L}/u.test(c);
  const isAllCaps = (idx: number) => {
    let s = idx;
    while (s > 0 && isLetter(chars[s - 1])) s--;
    let e = idx;
    while (e + 1 < chars.length && isLetter(chars[e + 1])) e++;
    let letters = 0;
    for (let k = s; k <= e; k++) {
      if (isLetter(chars[k])) {
        letters++;
        if (chars[k] !== chars[k].toUpperCase()) return false;
      }
    }
    return letters >= 2;
  };
  const applyCase = (latin: string, isUpper: boolean, allCaps: boolean) => {
    if (!isUpper || !latin) return latin;
    return allCaps ? latin.toUpperCase() : latin[0].toUpperCase() + latin.slice(1);
  };

  for (let i = 0; i < chars.length; ) {
    const ch = chars[i];
    const lower = ch.toLowerCase();
    const isUpper = ch !== lower;

    if ((lower === "и" || lower === "ы") && i + 1 < chars.length && chars[i + 1].toLowerCase() === "й") {
      const afterIsLetter = i + 2 < chars.length && isLetter(chars[i + 2]);
      if (!afterIsLetter) {
        out += applyCase(lower === "и" ? "iy" : "y", isUpper, isAllCaps(i));
        i += 2;
        continue;
      }
    }

    const prevLower = i > 0 ? chars[i - 1].toLowerCase() : null;
    let mapped: string | null = null;
    switch (lower) {
      case "а": mapped = "a"; break;
      case "б": mapped = "b"; break;
      case "в": mapped = "v"; break;
      case "г": mapped = "g"; break;
      case "д": mapped = "d"; break;
      case "е": mapped = !prevLower || !isLetter(prevLower) || IOTATING.has(prevLower) ? "ye" : "e"; break;
      case "ё": mapped = prevLower && HUSHING.has(prevLower) ? "o" : "yo"; break;
      case "ж": mapped = "zh"; break;
      case "з": mapped = "z"; break;
      case "и": mapped = "i"; break;
      case "й": mapped = "y"; break;
      case "к": mapped = "k"; break;
      case "л": mapped = "l"; break;
      case "м": mapped = "m"; break;
      case "н": mapped = "n"; break;
      case "о": mapped = "o"; break;
      case "п": mapped = "p"; break;
      case "р": mapped = "r"; break;
      case "с": mapped = "s"; break;
      case "т": mapped = "t"; break;
      case "у": mapped = "u"; break;
      case "ф": mapped = "f"; break;
      case "х": mapped = "kh"; break;
      case "ц": mapped = "ts"; break;
      case "ч": mapped = "ch"; break;
      case "ш": mapped = "sh"; break;
      case "щ": mapped = "shch"; break;
      case "ъ": mapped = ""; break;
      case "ы": mapped = "y"; break;
      case "ь": mapped = ""; break;
      case "э": mapped = "e"; break;
      case "ю": mapped = "yu"; break;
      case "я": mapped = "ya"; break;
      case "є": mapped = "ye"; break;
      case "і": mapped = "i"; break;
      case "ї": mapped = "yi"; break;
      case "ґ": mapped = "g"; break;
      case "ў": mapped = "w"; break;
    }

    if (mapped === null) {
      out += ch;
    } else if (mapped !== "") {
      out += applyCase(mapped, isUpper, isAllCaps(i));
    }
    i++;
  }
  return out;
}
