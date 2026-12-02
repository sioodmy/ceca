package dev.ceca.player.data.lyrics

import dev.ceca.player.data.model.LyricsLine
import dev.ceca.player.data.model.SyncedLyrics
import kotlin.math.roundToLong

/**
 * Pure-Kotlin parser for Ceca's YAML synced lyrics format (`serde_yaml` output)
 * and standard LRC fallback.
 *
 * Supports:
 * - Standard Ceca YAML:
 *   ```yaml
 *   lines:
 *   - time: 5.22
 *     text: Aha
 *   - time: 11.52s
 *     text: 'Single-quoted ''escaped'' text: with colons'
 *   ```
 * - Double-quoted YAML strings with standard escapes (`\"`, `\\`, `\n`, `\t`, `\uXXXX`)
 * - Single-quoted YAML strings with `''` escaping and folded continuations
 * - Block scalars (`|`, `|-`, `>`, `>-`)
 * - Both key orderings (`time` then `text`, or `text` then `time`)
 * - Legacy `'s'` suffix on timestamps (`11.52s`) and `mm:ss.xx` timestamps
 * - Standard `[mm:ss.xx]` LRC format fallback
 */
object LyricsParser {

    private val lrcTagRegex = Regex("""\[(\d{1,3}):(\d{1,2}(?:[.,]\d{1,3})?)]""")

    fun parse(raw: String): SyncedLyrics {
        val trimmed = raw.trimStart('\uFEFF').trim()
        if (trimmed.isEmpty()) return SyncedLyrics(emptyList())

        // Detect LRC format if lines begin with [mm:ss...]
        if (trimmed.lineSequence().any { lrcTagRegex.containsMatchIn(it.trimStart()) } &&
            !trimmed.startsWith("lines:")
        ) {
            return parseLrc(trimmed)
        }

        return parseCecaYaml(trimmed)
    }

    fun parseCecaYaml(content: String): SyncedLyrics {
        val rawLines = content.replace("\r\n", "\n").replace('\r', '\n').split('\n')
        val parsed = mutableListOf<LyricsLine>()

        var currentTimeMs: Long? = null
        var currentText: String? = null
        var inEntry = false

        fun flushEntry() {
            val t = currentTimeMs
            if (inEntry && t != null) {
                val cleanText = (currentText ?: "").trim()
                parsed += LyricsLine(
                    timeMs = t.coerceAtLeast(0L),
                    text = cleanText,
                    transliteration = CyrillicTransliterator.transliterateIfCyrillic(cleanText),
                )
            }
            currentTimeMs = null
            currentText = null
            inEntry = false
        }

        var i = 0
        while (i < rawLines.size) {
            val line = rawLines[i]
            val trimmed = line.trim()

            if (trimmed.isEmpty() || trimmed.startsWith("#") || trimmed == "lines:" || trimmed == "---") {
                i++
                continue
            }

            // Detect start of a YAML sequence item: "- ..."
            val isItemStart = trimmed.startsWith("- ") || trimmed == "-"
            val body = if (isItemStart) {
                flushEntry()
                inEntry = true
                trimmed.removePrefix("-").trimStart()
            } else {
                trimmed
            }

            if (body.isEmpty()) {
                i++
                continue
            }

            val colonIdx = body.indexOf(':')
            if (colonIdx <= 0) {
                i++
                continue
            }

            val key = body.substring(0, colonIdx).trim()
            val rawValue = body.substring(colonIdx + 1).trimStart()

            when (key) {
                "time" -> {
                    inEntry = true
                    currentTimeMs = parseTimeToMs(unquoteYamlScalar(rawValue))
                    i++
                }

                "text" -> {
                    inEntry = true
                    val (decoded, nextIndex) = readYamlStringValue(
                        rawValue = rawValue,
                        allLines = rawLines,
                        currentIndex = i,
                        keyIndent = leadingSpaces(line),
                    )
                    currentText = decoded
                    i = nextIndex
                }

                else -> {
                    i++
                }
            }
        }
        flushEntry()

        return SyncedLyrics(normalizeLines(parsed))
    }

    fun parseLrc(content: String): SyncedLyrics {
        val result = mutableListOf<LyricsLine>()
        for (rawLine in content.lineSequence()) {
            val line = rawLine.trim()
            if (line.isEmpty()) continue
            val matches = lrcTagRegex.findAll(line).toList()
            if (matches.isEmpty()) continue

            val lastEnd = matches.last().range.last + 1
            val text = line.substring(lastEnd).trim()
            val transliteration = CyrillicTransliterator.transliterateIfCyrillic(text)
            for (match in matches) {
                val mins = match.groupValues[1].toLongOrNull() ?: continue
                val secs = match.groupValues[2].replace(',', '.').toDoubleOrNull() ?: continue
                val ms = mins * 60_000L + (secs * 1000.0).roundToLong()
                result += LyricsLine(
                    timeMs = ms.coerceAtLeast(0L),
                    text = text,
                    transliteration = transliteration,
                )
            }
        }
        return SyncedLyrics(normalizeLines(result))
    }

    private fun normalizeLines(lines: List<LyricsLine>): List<LyricsLine> {
        if (lines.isEmpty()) return emptyList()
        val sorted = lines.sortedBy { it.timeMs }
        // Collapse consecutive blank instrumental cues while keeping meaningful instrumental breaks
        val cleaned = ArrayList<LyricsLine>(sorted.size)
        for (line in sorted) {
            val prev = cleaned.lastOrNull()
            if (line.isInstrumental && (prev == null || prev.isInstrumental)) {
                continue
            }
            cleaned += line
        }
        // Drop trailing blank instrumental cue at the very end if present
        while (cleaned.isNotEmpty() && cleaned.last().isInstrumental) {
            cleaned.removeAt(cleaned.lastIndex)
        }
        return cleaned
    }

    private fun parseTimeToMs(value: String): Long? {
        val cleaned = value.trim().removeSuffix("s").removeSuffix("S").trim()
        if (cleaned.isEmpty()) return null

        // Support mm:ss.xx just in case
        if (':' in cleaned) {
            val parts = cleaned.split(':')
            if (parts.size == 2) {
                val m = parts[0].toDoubleOrNull() ?: return null
                val s = parts[1].toDoubleOrNull() ?: return null
                return ((m * 60.0 + s) * 1000.0).roundToLong()
            }
        }
        val seconds = cleaned.toDoubleOrNull() ?: return null
        return (seconds * 1000.0).roundToLong()
    }

    private fun readYamlStringValue(
        rawValue: String,
        allLines: List<String>,
        currentIndex: Int,
        keyIndent: Int,
    ): Pair<String, Int> {
        // Block scalar: |, |-, |+, >, >-, >+
        if (rawValue == "|" || rawValue == "|-" || rawValue == "|+" ||
            rawValue == ">" || rawValue == ">-" || rawValue == ">+"
        ) {
            val folded = rawValue.startsWith(">")
            val buffer = StringBuilder()
            var idx = currentIndex + 1
            var blockIndent: Int? = null
            while (idx < allLines.size) {
                val nextLine = allLines[idx]
                if (nextLine.isBlank()) {
                    if (blockIndent != null) buffer.append('\n')
                    idx++
                    continue
                }
                val indent = leadingSpaces(nextLine)
                if (indent <= keyIndent) break
                if (blockIndent == null) blockIndent = indent
                val content = nextLine.drop(minOf(blockIndent, indent))
                if (buffer.isNotEmpty() && buffer.last() != '\n') {
                    buffer.append(if (folded) ' ' else '\n')
                }
                buffer.append(content)
                idx++
            }
            return buffer.toString().trimEnd() to idx
        }

        // Single-quoted YAML string (can span lines if wrapped by serde_yaml)
        if (rawValue.startsWith("'")) {
            val combined = StringBuilder(rawValue)
            var idx = currentIndex + 1
            while (!isClosedSingleQuoted(combined.toString()) && idx < allLines.size) {
                val next = allLines[idx].trim()
                if (combined.isNotEmpty()) combined.append(' ')
                combined.append(next)
                idx++
            }
            return decodeSingleQuoted(combined.toString()) to idx
        }

        // Double-quoted YAML string (can span lines if wrapped)
        if (rawValue.startsWith("\"")) {
            val combined = StringBuilder(rawValue)
            var idx = currentIndex + 1
            while (!isClosedDoubleQuoted(combined.toString()) && idx < allLines.size) {
                val next = allLines[idx].trim()
                if (combined.isNotEmpty()) combined.append(' ')
                combined.append(next)
                idx++
            }
            return decodeDoubleQuoted(combined.toString()) to idx
        }

        // Plain scalar (handle rare wrapped continuation lines that are more indented and not new keys)
        val combined = StringBuilder(rawValue)
        var idx = currentIndex + 1
        while (idx < allLines.size) {
            val next = allLines[idx]
            val nextTrim = next.trim()
            if (nextTrim.isEmpty() ||
                nextTrim.startsWith("-") ||
                nextTrim.startsWith("time:") ||
                nextTrim.startsWith("text:") ||
                leadingSpaces(next) <= keyIndent
            ) {
                break
            }
            if (combined.isNotEmpty()) combined.append(' ')
            combined.append(nextTrim)
            idx++
        }
        return combined.toString().trim() to idx
    }

    private fun unquoteYamlScalar(raw: String): String {
        val trimmed = raw.trim()
        return when {
            trimmed.startsWith("'") && isClosedSingleQuoted(trimmed) -> decodeSingleQuoted(trimmed)
            trimmed.startsWith("\"") && isClosedDoubleQuoted(trimmed) -> decodeDoubleQuoted(trimmed)
            else -> trimmed
        }
    }

    private fun isClosedSingleQuoted(s: String): Boolean {
        if (s.length < 2 || !s.startsWith("'")) return false
        var i = 1
        while (i < s.length) {
            if (s[i] == '\'') {
                if (i + 1 < s.length && s[i + 1] == '\'') {
                    i += 2
                    continue
                }
                return i == s.lastIndex
            }
            i++
        }
        return false
    }

    private fun decodeSingleQuoted(s: String): String {
        val trimmed = s.trim()
        val inner = if (trimmed.length >= 2 && trimmed.startsWith("'") && trimmed.endsWith("'")) {
            trimmed.substring(1, trimmed.length - 1)
        } else {
            trimmed.removePrefix("'")
        }
        return inner.replace("''", "'")
    }

    private fun isClosedDoubleQuoted(s: String): Boolean {
        if (s.length < 2 || !s.startsWith("\"")) return false
        var i = 1
        while (i < s.length) {
            val ch = s[i]
            if (ch == '\\') {
                i += 2
                continue
            }
            if (ch == '"') {
                return i == s.lastIndex
            }
            i++
        }
        return false
    }

    private fun decodeDoubleQuoted(s: String): String {
        val trimmed = s.trim()
        val inner = if (trimmed.length >= 2 && trimmed.startsWith("\"") && trimmed.endsWith("\"")) {
            trimmed.substring(1, trimmed.length - 1)
        } else {
            trimmed.removePrefix("\"")
        }
        val out = StringBuilder(inner.length)
        var i = 0
        while (i < inner.length) {
            val ch = inner[i]
            if (ch == '\\' && i + 1 < inner.length) {
                when (val next = inner[i + 1]) {
                    '"' -> { out.append('"'); i += 2 }
                    '\\' -> { out.append('\\'); i += 2 }
                    '/' -> { out.append('/'); i += 2 }
                    'n' -> { out.append('\n'); i += 2 }
                    'r' -> { out.append('\r'); i += 2 }
                    't' -> { out.append('\t'); i += 2 }
                    'u' -> {
                        if (i + 5 < inner.length) {
                            val hex = inner.substring(i + 2, i + 6)
                            val code = hex.toIntOrNull(16)
                            if (code != null) {
                                out.append(code.toChar())
                                i += 6
                            } else {
                                out.append(next); i += 2
                            }
                        } else {
                            out.append(next); i += 2
                        }
                    }
                    else -> { out.append(next); i += 2 }
                }
            } else {
                out.append(ch)
                i++
            }
        }
        return out.toString()
    }

    private fun leadingSpaces(line: String): Int {
        var count = 0
        while (count < line.length && (line[count] == ' ' || line[count] == '\t')) {
            count++
        }
        return count
    }
}
