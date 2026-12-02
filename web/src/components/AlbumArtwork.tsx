import React, { useState } from "react";
import { coverUrl } from "../api/client";
import { IconMusicNote } from "./Icons";

interface Props {
  coverPath: string | null | undefined;
  alt: string;
  size?: number | string;
  radius?: number;
  iconSize?: number;
  cacheBust?: number;
  className?: string;
}

export const AlbumArtwork: React.FC<Props> = ({
  coverPath,
  alt,
  size = 62,
  radius = 16,
  iconSize = 26,
  cacheBust,
  className = "",
}) => {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const src = coverUrl(coverPath, cacheBust);
  const showImage = Boolean(src && failedSrc !== src);

  return (
    <div
      className={`album-artwork ${className}`}
      style={{
        width: size,
        height: size,
        borderRadius: radius,
      }}
    >
      {showImage ? (
        <img
          src={src!}
          alt={alt}
          loading="lazy"
          decoding="async"
          onError={() => setFailedSrc(src)}
        />
      ) : (
        <span className="album-artwork-placeholder">
          <IconMusicNote size={iconSize} />
        </span>
      )}
    </div>
  );
};
