import React from "react";

interface Props {
  isPlaying: boolean;
  size?: number;
  className?: string;
}

/**
 * Minimal animated 3-bar equalizer indicator matching Android MiniEqualizer.kt.
 * Zero CSS animation frames when paused.
 */
export const MiniEqualizer: React.FC<Props> = ({ isPlaying, size = 16, className = "" }) => (
  <span
    className={`mini-eq ${isPlaying ? "is-playing" : "is-paused"} ${className}`}
    style={{ width: size, height: size }}
    aria-hidden="true"
  >
    <span className="mini-eq-bar b1" />
    <span className="mini-eq-bar b2" />
    <span className="mini-eq-bar b3" />
  </span>
);
