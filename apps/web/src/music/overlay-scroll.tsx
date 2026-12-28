// macOS / mygo-music style overlay scroll container:
// - Hides clunky OS scrollbar tracks consistently across platforms.
// - Applies any CSS maskImage / WebkitMaskImage to a non-scrolling outer clip
//   wrapper rather than the overflow-y scroller itself, preventing Chromium/Metal
//   compositor tile glitches during rapid scrolling.
// - Updates scrollbar thumb geometry imperatively via ref (zero React re-renders
//   during scroll) and fades the pill out ~950ms after scrolling stops.
// - Supports `suppressAutoScrollRef` so programmatic auto-follow (e.g. lyrics)
//   never flashes the scrollbar until the user actually scrolls manually.
import { type CSSProperties, type ReactNode, type RefObject, useCallback, useEffect, useRef, useState } from "react";

export function OverlayScrollArea({
  scrollRef: externalRef,
  className = "",
  style,
  trackInsetTop = 16,
  trackInsetBottom = 16,
  suppressAutoScrollRef,
  onWheel,
  onTouchMove,
  onScroll,
  children,
}: {
  scrollRef?: RefObject<HTMLDivElement | null>;
  className?: string;
  style?: CSSProperties;
  trackInsetTop?: number;
  trackInsetBottom?: number;
  suppressAutoScrollRef?: RefObject<number>;
  onWheel?: React.WheelEventHandler<HTMLDivElement>;
  onTouchMove?: React.TouchEventHandler<HTMLDivElement>;
  onScroll?: React.UIEventHandler<HTMLDivElement>;
  children: ReactNode;
}) {
  const internalRef = useRef<HTMLDivElement>(null);
  const elRef = externalRef ?? internalRef;
  const thumbElRef = useRef<HTMLDivElement>(null);
  const thumbGeomRef = useRef({ top: 0, height: 0, scrollable: false });
  const [scrollable, setScrollable] = useState(false);
  const [visible, setVisible] = useState(false);
  const [hoverTrack, setHoverTrack] = useState(false);
  const [dragging, setDragging] = useState(false);
  const hideTimerRef = useRef<number | null>(null);
  const dragRef = useRef<{ startY: number; startScroll: number; maxScroll: number; trackTravel: number } | null>(null);

  const measure = useCallback(() => {
    const el = elRef.current;
    if (!el) return;
    const { scrollTop, scrollHeight, clientHeight } = el;
    const maxScroll = scrollHeight - clientHeight;
    if (maxScroll <= 4 || clientHeight <= 0) {
      if (thumbGeomRef.current.scrollable) {
        thumbGeomRef.current = { top: 0, height: 0, scrollable: false };
        setScrollable(false);
      }
      return;
    }
    const trackH = Math.max(24, clientHeight - trackInsetTop - trackInsetBottom);
    const thumbH = Math.max(32, Math.min(trackH, (clientHeight / scrollHeight) * trackH));
    const travel = Math.max(0, trackH - thumbH);
    const top = trackInsetTop + (scrollTop / maxScroll) * travel;
    const wasScrollable = thumbGeomRef.current.scrollable;
    thumbGeomRef.current = { top, height: thumbH, scrollable: true };
    if (!wasScrollable) setScrollable(true);
    const thumbEl = thumbElRef.current;
    if (thumbEl) {
      thumbEl.style.transform = `translate3d(0, ${top.toFixed(1)}px, 0)`;
      thumbEl.style.height = `${thumbH.toFixed(1)}px`;
    }
  }, [elRef, trackInsetBottom, trackInsetTop]);

  const reveal = useCallback(() => {
    measure();
    setVisible(true);
    if (hideTimerRef.current) window.clearTimeout(hideTimerRef.current);
    hideTimerRef.current = window.setTimeout(() => setVisible(false), 950);
  }, [measure]);

  useEffect(() => {
    measure();
    const el = elRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [elRef, measure]);

  useEffect(() => {
    return () => {
      if (hideTimerRef.current) window.clearTimeout(hideTimerRef.current);
    };
  }, []);

  // Split mask properties onto the non-scrolling wrapper so the inner scrollport
  // stays on Chromium's fast compositor path without mask-tile corruption.
  let maskStyle: CSSProperties | undefined;
  let scrollerStyle: CSSProperties | undefined = style;
  if (style && (style.maskImage !== undefined || style.WebkitMaskImage !== undefined)) {
    const { maskImage, WebkitMaskImage, ...rest } = style;
    maskStyle = { maskImage, WebkitMaskImage };
    scrollerStyle = Object.keys(rest).length > 0 ? rest : undefined;
  }

  const showThumb = scrollable && (visible || hoverTrack || dragging);

  return (
    <div className="relative isolate flex min-h-0 flex-1 flex-col overflow-hidden [contain:layout_paint]">
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden" style={maskStyle}>
        <div
          ref={elRef}
          onScroll={(e) => {
            measure();
            if (!suppressAutoScrollRef || performance.now() > suppressAutoScrollRef.current) {
              reveal();
            }
            onScroll?.(e);
          }}
          onWheel={(e) => {
            if (suppressAutoScrollRef) suppressAutoScrollRef.current = 0;
            reveal();
            onWheel?.(e);
          }}
          onTouchMove={(e) => {
            if (suppressAutoScrollRef) suppressAutoScrollRef.current = 0;
            reveal();
            onTouchMove?.(e);
          }}
          style={scrollerStyle}
          className={`flex-1 overflow-y-auto overscroll-y-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${className}`}
        >
          {children}
        </div>
      </div>

      <div
        aria-hidden
        onPointerEnter={() => {
          measure();
          setHoverTrack(true);
        }}
        onPointerLeave={() => setHoverTrack(false)}
        className="absolute inset-y-0 right-0 z-20 w-3.5"
      >
        <div
          ref={thumbElRef}
          onPointerDown={(e) => {
            const el = elRef.current;
            if (!el || !thumbGeomRef.current.scrollable) return;
            e.preventDefault();
            e.stopPropagation();
            e.currentTarget.setPointerCapture(e.pointerId);
            const trackH = Math.max(24, el.clientHeight - trackInsetTop - trackInsetBottom);
            const travel = Math.max(1, trackH - thumbGeomRef.current.height);
            dragRef.current = {
              startY: e.clientY,
              startScroll: el.scrollTop,
              maxScroll: Math.max(1, el.scrollHeight - el.clientHeight),
              trackTravel: travel,
            };
            setDragging(true);
            setVisible(true);
          }}
          onPointerMove={(e) => {
            const d = dragRef.current;
            const el = elRef.current;
            if (!d || !el) return;
            const dy = e.clientY - d.startY;
            el.scrollTop = Math.max(0, Math.min(d.maxScroll, d.startScroll + (dy / d.trackTravel) * d.maxScroll));
            measure();
          }}
          onPointerUp={() => {
            if (!dragRef.current) return;
            dragRef.current = null;
            setDragging(false);
            reveal();
          }}
          onPointerCancel={() => {
            dragRef.current = null;
            setDragging(false);
          }}
          style={{
            transform: `translate3d(0, ${thumbGeomRef.current.top}px, 0)`,
            height: `${thumbGeomRef.current.height}px`,
            opacity: showThumb ? 1 : 0,
            transition: dragging
              ? "opacity 150ms ease, background-color 150ms ease, width 150ms ease"
              : "opacity 420ms ease, background-color 150ms ease, width 150ms ease",
          }}
          className={`absolute right-1 cursor-pointer rounded-full ${
            dragging || hoverTrack ? "w-[6px] bg-white/48" : "w-[4px] bg-white/28"
          }`}
        />
      </div>
    </div>
  );
}
