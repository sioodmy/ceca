import React, { useEffect, useMemo, useRef } from "react";
import type { SyncedLyrics } from "../types";
import { activeLyricIndexAt, transliterateIfCyrillic } from "../utils/format";
import { IconEdit, IconLyrics } from "./Icons";

interface Props {
  lyrics: SyncedLyrics;
  positionMs: number;
  isPlaying: boolean;
  onSeekToMs: (ms: number) => void;
  onOpenEditor?: () => void;
}

/**
 * Immersive, minimalist synced lyrics canvas matching Android SyncedLyricsView.kt:
 * - Bold expressive typography, active line scale & contrast transition
 * - Automatic Cyrillic -> Latin transliteration subtitle
 * - Pulsing 3-dot instrumental interludes
 * - Soft vertical fade mask top & bottom
 * - Smart manual-scroll pause (3.5s) before resuming auto-scroll
 */
export const SyncedLyricsView: React.FC<Props> = ({
  lyrics,
  positionMs,
  isPlaying,
  onSeekToMs,
  onOpenEditor,
}) => {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const lineRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const lastManualScrollRef = useRef<number>(0);

  const normalizedLines = useMemo(() => {
    const out = [];
    for (const line of lyrics.lines) {
      const isInst = !line.text.trim();
      const prev = out[out.length - 1];
      if (isInst && (!prev || !prev.text.trim())) continue;
      out.push({
        ...line,
        transliteration: line.transliteration || transliterateIfCyrillic(line.text),
      });
    }
    while (out.length > 0 && !out[out.length - 1].text.trim()) {
      out.pop();
    }
    return out;
  }, [lyrics]);

  const activeIndex = useMemo(
    () => activeLyricIndexAt(normalizedLines, positionMs),
    [normalizedLines, positionMs],
  );

  useEffect(() => {
    if (activeIndex < 0) return;
    const el = lineRefs.current[activeIndex];
    const container = containerRef.current;
    if (!el || !container) return;

    const elapsed = Date.now() - lastManualScrollRef.current;
    const scrollNow = () => {
      const targetTop = el.offsetTop - container.clientHeight * 0.34;
      container.scrollTo({ top: Math.max(0, targetTop), behavior: "smooth" });
    };

    if (elapsed < 3500) {
      const timer = window.setTimeout(scrollNow, 3500 - elapsed);
      return () => window.clearTimeout(timer);
    }
    scrollNow();
  }, [activeIndex, normalizedLines]);

  if (normalizedLines.length === 0) {
    return (
      <div className="lyrics-empty">
        <IconLyrics size={42} className="lyrics-empty-icon" />
        <div className="lyrics-empty-title">Brak zsynchronizowanego tekstu</div>
        <div className="lyrics-empty-sub">
          Ten utwór nie ma jeszcze pliku .yaml w bibliotece Ceca
        </div>
        {onOpenEditor && (
          <button type="button" className="m3-tonal-btn" onClick={onOpenEditor}>
            <IconEdit size={18} />
            <span>Dodaj lub pobierz z lrcdb</span>
          </button>
        )}
      </div>
    );
  }

  return (
    <div
      ref={containerRef}
      className="synced-lyrics-scroll"
      onWheel={() => {
        lastManualScrollRef.current = Date.now();
      }}
      onTouchStart={() => {
        lastManualScrollRef.current = Date.now();
      }}
    >
      <div className="synced-lyrics-list">
        {normalizedLines.map((line, idx) => {
          const isActive = idx === activeIndex;
          const isPast = activeIndex >= 0 && idx < activeIndex;
          const isInst = !line.text.trim();

          return (
            <button
              key={`${idx}_${line.time}`}
              ref={(node) => {
                lineRefs.current[idx] = node;
              }}
              type="button"
              className={`synced-lyric-line ${isActive ? "is-active" : isPast ? "is-past" : "is-future"} ${isInst ? "is-instrumental" : ""}`}
              onClick={() => {
                lastManualScrollRef.current = 0;
                onSeekToMs(Math.round(line.time * 1000));
              }}
            >
              {isInst ? (
                <span className={`interlude-dots ${isActive && isPlaying ? "is-pulsing" : ""}`}>
                  <span className="dot d1" />
                  <span className="dot d2" />
                  <span className="dot d3" />
                </span>
              ) : (
                <>
                  <span className="synced-lyric-text">{line.text}</span>
                  {line.transliteration && (
                    <span className="synced-lyric-translit">{line.transliteration}</span>
                  )}
                </>
              )}
            </button>
          );
        })}
      </div>
    </div>
  );
};
