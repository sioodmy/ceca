package dev.ceca.player

import dev.ceca.player.data.lyrics.CyrillicTransliterator
import dev.ceca.player.data.lyrics.LyricsParser
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class LyricsParserTest {

    @Test
    fun parsesStandardCecaYaml() {
        val yaml = """
            lines:
            - time: 5.22
              text: Aha
            - time: 11.7
              text: Życie jest za krótkie
            - time: 14.66
              text: 'Jak tylko to słyszę, to myślę: "That''s right"'
        """.trimIndent()

        val parsed = LyricsParser.parse(yaml)
        assertEquals(3, parsed.lines.size)
        assertEquals(5_220L, parsed.lines[0].timeMs)
        assertEquals("Aha", parsed.lines[0].text)
        assertNull(parsed.lines[0].transliteration)
        assertEquals(11_700L, parsed.lines[1].timeMs)
        assertEquals("Życie jest za krótkie", parsed.lines[1].text)
        assertNull(parsed.lines[1].transliteration)
        assertEquals(14_660L, parsed.lines[2].timeMs)
        assertEquals("""Jak tylko to słyszę, to myślę: "That's right"""", parsed.lines[2].text)
    }

    @Test
    fun parsesLegacySecondsSuffixAndInstrumentalBreaks() {
        val yaml = """
            lines:
            - time: 30.75s
              text: One more time
            - time: 33.18s
              text: ''
            - time: 35.00s
              text: ''
            - time: 46.35s
              text: '''Cause there''s something between us anyway'
            - time: 49.25s
              text: ''
        """.trimIndent()

        val parsed = LyricsParser.parse(yaml)
        assertEquals(3, parsed.lines.size)
        assertEquals(30_750L, parsed.lines[0].timeMs)
        assertEquals("One more time", parsed.lines[0].text)
        assertTrue(parsed.lines[1].isInstrumental)
        assertEquals(33_180L, parsed.lines[1].timeMs)
        assertEquals(46_350L, parsed.lines[2].timeMs)
        assertEquals("'Cause there's something between us anyway", parsed.lines[2].text)
    }

    @Test
    fun parsesLrcFallbackFormat() {
        val lrc = """
            [00:05.22] First line
            [01:02.50] Second line
        """.trimIndent()

        val parsed = LyricsParser.parse(lrc)
        assertEquals(2, parsed.lines.size)
        assertEquals(5_220L, parsed.lines[0].timeMs)
        assertEquals("First line", parsed.lines[0].text)
        assertEquals(62_500L, parsed.lines[1].timeMs)
        assertEquals("Second line", parsed.lines[1].text)
    }

    @Test
    fun transliteratesCyrillicLyricsToLatinSubtext() {
        val yaml = """
            lines:
            - time: 28.52
              text: Струн провода, ток по рукам
            - time: 45.42
              text: И перчатки в карманах шепчут
            - time: 56.62
              text: 'Но странный стук зовет: "В дорогу!"'
            - time: 78.64
              text: 'Я скажу одно лишь слово: "Верь!"'
            - time: 90.00
              text: Still English Only
        """.trimIndent()

        val parsed = LyricsParser.parse(yaml)
        assertEquals("Strun provoda, tok po rukam", parsed.lines[0].transliteration)
        assertEquals("I perchatki v karmanakh shepchut", parsed.lines[1].transliteration)
        assertEquals("""No stranny stuk zovet: "V dorogu!"""", parsed.lines[2].transliteration)
        assertEquals("""Ya skazhu odno lish slovo: "Ver!"""", parsed.lines[3].transliteration)
        assertNull(parsed.lines[4].transliteration)
    }

    @Test
    fun handlesYoIotationAndAllCapsInCyrillic() {
        assertEquals("Bely sneg, sery lyod", CyrillicTransliterator.transliterate("Белый снег, серый лёд"))
        assertEquals("KINO — Zvezda", CyrillicTransliterator.transliterate("КИНО — Звезда"))
        assertEquals("Yeshcho odin shans", CyrillicTransliterator.transliterate("Ещё один шанс"))
        assertNull(CyrillicTransliterator.transliterateIfCyrillic("Życie jest za krótkie"))
    }

    @Test
    fun activeIndexBinarySearchTracksTimestampsAccurately() {
        val yaml = """
            lines:
            - time: 5.0
              text: Line A
            - time: 10.5
              text: Line B
            - time: 20.0
              text: Line C
        """.trimIndent()

        val lyrics = LyricsParser.parse(yaml)
        assertEquals(-1, lyrics.activeIndexAt(0L))
        assertEquals(-1, lyrics.activeIndexAt(4_999L))
        assertEquals(0, lyrics.activeIndexAt(5_000L))
        assertEquals(0, lyrics.activeIndexAt(10_499L))
        assertEquals(1, lyrics.activeIndexAt(10_500L))
        assertEquals(2, lyrics.activeIndexAt(25_000L))
    }

    @Test
    fun parsesAllLocalMusicLibraryYamlFilesIfPresent() {
        val musicDir = File(System.getProperty("user.home"), "Music")
        if (!musicDir.isDirectory) return

        val yamlFiles = musicDir.walkTopDown().filter { it.isFile && it.extension == "yaml" }.toList()
        if (yamlFiles.isEmpty()) return

        for (file in yamlFiles) {
            val parsed = LyricsParser.parse(file.readText(Charsets.UTF_8))
            assertTrue("Expected non-empty lyrics for ${file.name}", !parsed.isEmpty)
            for (idx in 1 until parsed.lines.size) {
                assertTrue(
                    "Timestamps must be sorted in ${file.name}",
                    parsed.lines[idx].timeMs >= parsed.lines[idx - 1].timeMs,
                )
            }
        }
    }
}
