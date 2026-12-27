// The logo of libs/design/brand: the square M mark and full wordmark in
// their gradient, drawn inline so that they need no request and scale cleanly.
import { useId } from "react";

const wordmark =
  "M0 64V0H14L30 30L46 0H60V64H48V24L34 50H26L12 24V64ZM80 20H114V64H80L70 54V30ZM86 32L82 36V48L86 52H102V32ZM124 20H137L146 44.7L155 20H168L152 64H140ZM178 20H190V64H178ZM178 2H190V14H178ZM210 20H234L244 30V54L234 64H210L200 54V30ZM216 32L212 36V48L216 52H228L232 48V36L228 32Z";

/** The compact square Mavio "M" mark (libs/design/brand/mark.svg). */
export function Mark({ size = 26, className }: { size?: number; className?: string }) {
  const uid = useId().replace(/[^\w-]/g, "");
  const fillId = `markfill${uid}`;
  const shadeId = `markshade${uid}`;
  return (
    <svg viewBox="18 18 64 64" width={size} height={size} className={className} role="img" aria-label="Mavio">
      <defs>
        <linearGradient id={fillId} gradientUnits="userSpaceOnUse" x1="18" y1="14" x2="82" y2="86">
          <stop offset="0" stopColor="#FFD34E" />
          <stop offset="0.45" stopColor="#FF9A2E" />
          <stop offset="1" stopColor="#F0412F" />
        </linearGradient>
        <linearGradient id={shadeId} gradientUnits="userSpaceOnUse" x1="0" y1="18" x2="0" y2="58">
          <stop offset="0" stopColor="#5A0E06" stopOpacity="0.55" />
          <stop offset="1" stopColor="#5A0E06" stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d="M18 18H34V82H18ZM66 18H82V82H66Z" fill={`url(#${fillId})`} />
      <path d="M18 18H34V82H18ZM66 18H82V82H66Z" fill={`url(#${shadeId})`} />
      <path d="M18 18H34L58 66H42ZM66 18H82L58 66H42Z" fill={`url(#${fillId})`} />
    </svg>
  );
}

/** The Mavio wordmark, as tall as height. */
export function Wordmark({ height = 22, className }: { height?: number; className?: string }) {
  const id = `wordmark${useId().replace(/[^\w-]/g, "")}`;
  return (
    <svg viewBox="0 0 244 64" height={height} width={(height * 244) / 64} className={className} role="img" aria-label="Mavio">
      <defs>
        <linearGradient id={id} gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="244" y2="64">
          <stop offset="0" stopColor="#FFD34E" />
          <stop offset="0.45" stopColor="#FF9A2E" />
          <stop offset="1" stopColor="#F0412F" />
        </linearGradient>
      </defs>
      <path d={wordmark} fill={`url(#${id})`} fillRule="evenodd" />
    </svg>
  );
}
