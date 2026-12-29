// Crisp Apple Music / MyGo Music-style media transport and player bar icons.
// Designed specifically for music playback surfaces (twin-triangle prev/next,
// rounded play/pause, delicate shuffle/repeat, quote-bubble lyrics, and queue).

interface IconProps {
  size?: number;
  className?: string;
}

/** Rounded solid play triangle (optically shifted right by 1 unit to look centered). */
export function MusicPlayIcon({ size = 20, className }: IconProps) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" className={className} aria-hidden>
      <path d="M7.5 4.85c0-1.15 1.24-1.87 2.24-1.3l10.65 6.15c1 .58 1 2.02 0 2.6L9.74 18.45c-1 .57-2.24-.15-2.24-1.3V4.85Z" />
    </svg>
  );
}

/** Rounded twin pause bars. */
export function MusicPauseIcon({ size = 20, className }: IconProps) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" className={className} aria-hidden>
      <rect x="6" y="4.5" width="4.4" height="15" rx="1.6" />
      <rect x="13.6" y="4.5" width="4.4" height="15" rx="1.6" />
    </svg>
  );
}

/** Apple Music / MyGo Music twin-triangle Previous icon. */
export function MusicPrevIcon({ size = 18, className }: IconProps) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" className={className} aria-hidden>
      <path d="M11.6 12.88c-.68-.4-.68-1.36 0-1.76l7.8-4.58c.67-.4 1.52.08 1.52.88v9.16c0 .8-.85 1.28-1.52.88l-7.8-4.58Z" />
      <path d="M3.1 12.88c-.68-.4-.68-1.36 0-1.76l7.8-4.58c.67-.4 1.52.08 1.52.88v9.16c0 .8-.85 1.28-1.52.88l-7.8-4.58Z" />
    </svg>
  );
}

/** Apple Music / MyGo Music twin-triangle Next icon. */
export function MusicNextIcon({ size = 18, className }: IconProps) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" className={className} aria-hidden>
      <path d="M12.4 11.12c.68.4.68 1.36 0 1.76l-7.8 4.58c-.67.4-1.52-.08-1.52-.88V7.42c0-.8.85-1.28 1.52-.88l7.8 4.58Z" />
      <path d="M20.9 11.12c.68.4.68 1.36 0 1.76l-7.8 4.58c-.67.4-1.52-.08-1.52-.88V7.42c0-.8.85-1.28 1.52-.88l7.8 4.58Z" />
    </svg>
  );
}

/** Delicate stroke shuffle arrows. */
export function MusicShuffleIcon({ size = 15, className }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden
    >
      <path d="M16 3h5v5" />
      <path d="M4 20 21 3" />
      <path d="M21 16v5h-5" />
      <path d="M15 15l6 6" />
      <path d="M4 4l5 5" />
    </svg>
  );
}

/** Delicate stroke repeat loop (optional "1" badge for single-track repeat). */
export function MusicRepeatIcon({ size = 15, one = false, className }: IconProps & { one?: boolean }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden
    >
      <path d="m17 2 4 4-4 4" />
      <path d="M3 11V9a4 4 0 0 1 4-4h14" />
      <path d="m7 22-4-4 4-4" />
      <path d="M21 13v2a4 4 0 0 1-4 4H3" />
      {one && (
        <text
          x="12"
          y="14.6"
          textAnchor="middle"
          fill="currentColor"
          stroke="none"
          fontSize="7.5"
          fontWeight="800"
        >
          1
        </text>
      )}
    </svg>
  );
}

/** Quote-bubble lyrics icon (matching MyGo Music / Apple Music). */
export function MusicLyricsIcon({ size = 17, className }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden
    >
      <path d="M5 5.5A2.5 2.5 0 0 1 7.5 3h9A2.5 2.5 0 0 1 19 5.5v9a2.5 2.5 0 0 1-2.5 2.5H10l-4.2 3.2A.5.5 0 0 1 5 19.8V5.5Z" />
      <path d="M9 8h6" />
      <path d="M9 11.5h4.5" />
    </svg>
  );
}

/** Clean queue / playlist lines with small play indicator (matching MyGo Music). */
export function MusicQueueIcon({ size = 17, className }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden
    >
      <path d="M4 6h16" />
      <path d="M4 12h11" />
      <path d="M4 18h9" />
      <path d="m17 13.5 4.2 2.5-4.2 2.5v-5Z" fill="currentColor" stroke="none" />
    </svg>
  );
}

/** Sleek thin-stroke heart icon (outline when unliked, solid when liked). */
export function MusicHeartIcon({ size = 17, filled = false, className }: IconProps & { filled?: boolean }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill={filled ? "currentColor" : "none"}
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden
    >
      <path d="M12 20.2s-7.2-4.4-9.3-8.6C1.1 8.4 2.8 4.8 6.4 4.3c2.1-.3 4.1.7 5.6 2.4 1.5-1.7 3.5-2.7 5.6-2.4 3.6.5 5.3 4.1 3.7 7.3-2.1 4.2-9.3 8.6-9.3 8.6Z" />
    </svg>
  );
}

/** Crisp horizontal three-dots menu icon. */
export function MusicMoreIcon({ size = 18, className }: IconProps) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" className={className} aria-hidden>
      <circle cx="5.5" cy="12" r="1.55" />
      <circle cx="12" cy="12" r="1.55" />
      <circle cx="18.5" cy="12" r="1.55" />
    </svg>
  );
}

/** Bold Apple Music / SF Symbols-style sculpted speaker with sweeping sound wave arcs. */
export function MusicVolumeIcon({ size = 18, level = 1, className }: IconProps & { level?: number }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      className={className}
      aria-hidden
    >
      {/* Solid sculpted speaker body with generous proportions and smooth rounded shoulders */}
      <path
        fill="currentColor"
        d="M11.15 4.18a1.15 1.15 0 0 1 1.85.91v13.82a1.15 1.15 0 0 1-1.85.91l-4.5-3.48a1.6 1.6 0 0 0-.98-.34H3.6A1.6 1.6 0 0 1 2 14.4V9.6A1.6 1.6 0 0 1 3.6 8h2.07c.36 0 .7-.12.98-.34l4.5-3.48Z"
      />
      {level <= 0.001 ? (
        <g stroke="currentColor" strokeWidth="2.1" strokeLinecap="round">
          <path d="m16.2 9.1 5.6 5.8" />
          <path d="m21.8 9.1-5.6 5.8" />
        </g>
      ) : (
        <g stroke="currentColor" strokeWidth="2.05" strokeLinecap="round">
          <path d="M16 8.3a5.2 5.2 0 0 1 0 7.4" />
          {level >= 0.45 && <path d="M19.2 5.2a9.6 9.6 0 0 1 0 13.6" />}
        </g>
      )}
    </svg>
  );
}
