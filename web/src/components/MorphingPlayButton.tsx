import React from "react";
import { IconPause, IconPlay } from "./Icons";

interface Props {
  isPlaying: boolean;
  onClick: (e: React.MouseEvent) => void;
  size?: number;
  iconSize?: number;
  className?: string;
  title?: string;
}

/**
 * Material 3 Expressive Play/Pause button that physically morphs between a crisp Circle (paused)
 * and a soft rounded Squircle (playing) with spring physics — matching Android MorphingPlayButton.kt.
 */
export const MorphingPlayButton: React.FC<Props> = ({
  isPlaying,
  onClick,
  size = 74,
  iconSize = 34,
  className = "",
  title,
}) => {
  return (
    <button
      type="button"
      className={`morph-play-btn ${isPlaying ? "is-playing" : "is-paused"} ${className}`}
      style={{
        width: size,
        height: size,
        borderRadius: isPlaying ? `${Math.round(size * 0.30)}px` : "50%",
      }}
      onClick={onClick}
      aria-label={isPlaying ? "Pauza" : "Odtwórz"}
      title={title ?? (isPlaying ? "Pauza (Spacja)" : "Odtwórz (Spacja)")}
    >
      <span className="morph-play-icon-wrap" key={isPlaying ? "pause" : "play"}>
        {isPlaying ? <IconPause size={iconSize} /> : <IconPlay size={iconSize} />}
      </span>
    </button>
  );
};
