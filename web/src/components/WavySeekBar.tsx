import React, { useEffect, useRef, useState } from "react";

interface Props {
  progress: number; // 0..1
  isPlaying: boolean;
  activeColor: string;
  onSeekPreview?: (fraction: number) => void;
  onSeekCommit: (fraction: number) => void;
}

/**
 * Interactive Material 3 Expressive wavy audio seekbar (1:1 port of Android WavySeekBar.kt).
 * Animates sinusoidal wave only while playing and not scrubbing (zero CPU cost when paused).
 */
export const WavySeekBar: React.FC<Props> = ({
  progress,
  isPlaying,
  activeColor,
  onSeekPreview,
  onSeekCommit,
}) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [isDragging, setIsDragging] = useState(false);
  const [dragFraction, setDragFraction] = useState(progress);

  const stateRef = useRef({
    progress: 0,
    isPlaying: false,
    isDragging: false,
    activeColor,
    amplitudeFactor: 0,
    thumbScale: 1,
    phase: 0,
  });

  stateRef.current.progress = isDragging ? dragFraction : Math.max(0, Math.min(1, progress));
  stateRef.current.isPlaying = isPlaying;
  stateRef.current.isDragging = isDragging;
  stateRef.current.activeColor = activeColor;

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    let rafId = 0;
    let lastTs = performance.now();

    const draw = (ts: number) => {
      const dt = Math.min(0.05, (ts - lastTs) / 1000);
      lastTs = ts;

      const s = stateRef.current;
      const targetAmp = s.isPlaying && !s.isDragging ? 1 : 0;
      const targetThumb = s.isDragging ? 1.25 : 1;

      s.amplitudeFactor += (targetAmp - s.amplitudeFactor) * Math.min(1, dt * 10);
      s.thumbScale += (targetThumb - s.thumbScale) * Math.min(1, dt * 16);
      if (Math.abs(targetAmp - s.amplitudeFactor) < 0.005) s.amplitudeFactor = targetAmp;
      if (Math.abs(targetThumb - s.thumbScale) < 0.005) s.thumbScale = targetThumb;

      if (s.amplitudeFactor > 0.01) {
        s.phase = (s.phase + (dt * Math.PI * 2) / 1.5) % (Math.PI * 2);
      }

      const rect = canvas.getBoundingClientRect();
      const dpr = window.devicePixelRatio || 1;
      const w = Math.max(1, Math.floor(rect.width));
      const h = Math.max(1, Math.floor(rect.height));
      if (canvas.width !== Math.floor(w * dpr) || canvas.height !== Math.floor(h * dpr)) {
        canvas.width = Math.floor(w * dpr);
        canvas.height = Math.floor(h * dpr);
      }

      const ctx = canvas.getContext("2d");
      if (ctx) {
        ctx.save();
        ctx.scale(dpr, dpr);
        ctx.clearRect(0, 0, w, h);

        const centerY = h / 2;
        const strokePx = 3.5;
        const thumbWidth = 4 * s.thumbScale;
        const thumbHeight = 18 * s.thumbScale;
        const inset = thumbWidth / 2 + 2;
        const trackStart = inset;
        const trackEnd = Math.max(trackStart, w - inset);
        const trackWidth = Math.max(1, trackEnd - trackStart);
        const thumbX = trackStart + trackWidth * s.progress;
        const gap = 6;

        const computedStyle = getComputedStyle(canvas);
        const inactiveColor =
          computedStyle.getPropertyValue("--seek-inactive").trim() || "rgba(230,225,233,0.18)";

        // Inactive right rail
        const inactiveStart = Math.min(trackEnd, thumbX + gap);
        if (inactiveStart < trackEnd) {
          ctx.beginPath();
          ctx.strokeStyle = inactiveColor;
          ctx.lineWidth = strokePx;
          ctx.lineCap = "round";
          ctx.moveTo(inactiveStart, centerY);
          ctx.lineTo(trackEnd, centerY);
          ctx.stroke();
        }

        // Active wavy left rail
        const activeEnd = Math.max(trackStart, thumbX - gap);
        if (activeEnd > trackStart) {
          const maxAmp = 3.2 * s.amplitudeFactor;
          const wavelength = 24;
          const k = (Math.PI * 2) / wavelength;

          ctx.beginPath();
          ctx.strokeStyle = s.activeColor;
          ctx.lineWidth = strokePx;
          ctx.lineCap = "round";
          ctx.lineJoin = "round";

          if (maxAmp < 0.12) {
            ctx.moveTo(trackStart, centerY);
            ctx.lineTo(activeEnd, centerY);
          } else {
            const activeSpan = Math.max(1, activeEnd - trackStart);
            const spanScale = Math.min(1, activeSpan / 16);
            const step = 2.5;
            let first = true;
            for (let x = trackStart; x <= activeEnd; x += step) {
              const endTaper = Math.min(1, (activeEnd - x) / 12);
              const startTaper = Math.min(1, (x - trackStart) / 8);
              const env = Math.min(endTaper, startTaper, spanScale);
              const y = centerY + Math.sin(k * (x - trackStart) - s.phase) * maxAmp * env;
              if (first) {
                ctx.moveTo(x, y);
                first = false;
              } else {
                ctx.lineTo(x, y);
              }
            }
            ctx.lineTo(activeEnd, centerY);
          }
          ctx.stroke();
        }

        // Vertical rounded pill thumb
        const tx = thumbX - thumbWidth / 2;
        const ty = centerY - thumbHeight / 2;
        const r = thumbWidth / 2;
        ctx.fillStyle = s.activeColor;
        ctx.beginPath();
        ctx.roundRect(tx, ty, thumbWidth, thumbHeight, r);
        ctx.fill();

        ctx.restore();
      }

      const needsMoreFrames =
        s.amplitudeFactor > 0.005 ||
        s.amplitudeFactor !== targetAmp ||
        s.thumbScale !== targetThumb;
      if (needsMoreFrames) {
        rafId = requestAnimationFrame(draw);
      }
    };

    rafId = requestAnimationFrame(draw);
    return () => cancelAnimationFrame(rafId);
  }, [progress, isPlaying, isDragging, dragFraction, activeColor]);

  const computeFraction = (clientX: number) => {
    const canvas = canvasRef.current;
    if (!canvas) return 0;
    const rect = canvas.getBoundingClientRect();
    return Math.max(0, Math.min(1, (clientX - rect.left) / Math.max(1, rect.width)));
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId);
    const frac = computeFraction(e.clientX);
    setIsDragging(true);
    setDragFraction(frac);
    onSeekPreview?.(frac);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!isDragging) return;
    const frac = computeFraction(e.clientX);
    setDragFraction(frac);
    onSeekPreview?.(frac);
  };

  const handlePointerUp = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!isDragging) return;
    const frac = computeFraction(e.clientX);
    setIsDragging(false);
    setDragFraction(frac);
    onSeekCommit(frac);
  };

  return (
    <canvas
      ref={canvasRef}
      className="wavy-seekbar"
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={handlePointerUp}
      onPointerCancel={() => setIsDragging(false)}
    />
  );
};
