package dev.ceca.player.data.lyrics

/**
 * Context-aware Cyrillic -> Latin transliterator for synced lyrics.
 * Returns `null` when the line contains no Cyrillic letters so non-Cyrillic lyrics
 * remain untouched.
 */
object CyrillicTransliterator {

    fun containsCyrillic(text: String): Boolean {
        for (ch in text) {
            if (ch in '\u0400'..'\u04FF' || ch in '\u0500'..'\u052F') {
                return true
            }
        }
        return false
    }

    fun transliterateIfCyrillic(text: String): String? {
        if (text.isBlank() || !containsCyrillic(text)) return null
        return transliterate(text)
    }

    fun transliterate(text: String): String {
        val out = StringBuilder(text.length + text.length / 4)
        var i = 0
        while (i < text.length) {
            val ch = text[i]
            val lower = ch.lowercaseChar()
            val isUpper = ch != lower

            // Handle clean Russian adjective/noun endings "-ий" / "-ый" -> "iy" / "y"
            if ((lower == 'и' || lower == 'ы') && i + 1 < text.length) {
                val nextLower = text[i + 1].lowercaseChar()
                if (nextLower == 'й') {
                    val afterNextIsLetter = i + 2 < text.length && text[i + 2].isLetter()
                    if (!afterNextIsLetter) {
                        val ending = if (lower == 'и') "iy" else "y"
                        out.append(applyCase(ending, isUpper, isAllCapsWord(text, i)))
                        i += 2
                        continue
                    }
                }
            }

            val prevChar = if (i > 0) text[i - 1] else null
            val prevLower = prevChar?.lowercaseChar()

            val mapped = when (lower) {
                'а' -> "a"
                'б' -> "b"
                'в' -> "v"
                'г' -> "g"
                'д' -> "d"
                'е' -> if (shouldIotateE(prevLower)) "ye" else "e"
                'ё' -> if (prevLower in hushingConsonants) "o" else "yo"
                'ж' -> "zh"
                'з' -> "z"
                'и' -> "i"
                'й' -> "y"
                'к' -> "k"
                'л' -> "l"
                'м' -> "m"
                'н' -> "n"
                'о' -> "o"
                'п' -> "p"
                'р' -> "r"
                'с' -> "s"
                'т' -> "t"
                'у' -> "u"
                'ф' -> "f"
                'х' -> "kh"
                'ц' -> "ts"
                'ч' -> "ch"
                'ш' -> "sh"
                'щ' -> "shch"
                'ъ' -> ""
                'ы' -> "y"
                'ь' -> ""
                'э' -> "e"
                'ю' -> "yu"
                'я' -> "ya"
                // Ukrainian / Belarusian extras
                'є' -> "ye"
                'і' -> "i"
                'ї' -> "yi"
                'ґ' -> "g"
                'ў' -> "w"
                else -> null
            }

            if (mapped == null) {
                out.append(ch)
            } else if (mapped.isNotEmpty()) {
                out.append(applyCase(mapped, isUpper, isAllCapsWord(text, i)))
            }
            i++
        }
        return out.toString()
    }

    private fun shouldIotateE(prevLower: Char?): Boolean {
        if (prevLower == null || !prevLower.isLetter()) return true
        return prevLower in iotatingPredecessors
    }

    private fun isAllCapsWord(text: String, index: Int): Boolean {
        var start = index
        while (start > 0 && text[start - 1].isLetter()) start--
        var end = index
        while (end + 1 < text.length && text[end + 1].isLetter()) end++

        var letterCount = 0
        for (idx in start..end) {
            val c = text[idx]
            if (c.isLetter()) {
                letterCount++
                if (!c.isUpperCase()) return false
            }
        }
        return letterCount >= 2
    }

    private fun applyCase(latin: String, isUpper: Boolean, allCapsWord: Boolean): String {
        if (!isUpper || latin.isEmpty()) return latin
        return if (allCapsWord) {
            latin.uppercase()
        } else {
            latin.replaceFirstChar { it.uppercaseChar() }
        }
    }

    private val iotatingPredecessors = setOf(
        'а', 'е', 'ё', 'и', 'й', 'о', 'у', 'ы', 'э', 'ю', 'я', 'ь', 'ъ',
        'і', 'ї', 'є',
    )

    private val hushingConsonants = setOf('ж', 'ч', 'ш', 'щ')
}
