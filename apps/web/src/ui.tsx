// The core components of libs/design/components.md for the web: cards,
// shelves, grids and status views.
import { durationMs, timestampDate } from "@bufbuild/protobuf/wkt";
import type { Item } from "@mavio/proto/mavio/library/v1/item_pb";
import { ImageKind, ItemKind } from "@mavio/proto/mavio/library/v1/item_pb";
import { type Library, LibraryKind } from "@mavio/proto/mavio/library/v1/library_pb";
import { artwork, type Server, thumbOf, usePrefetchItem } from "@mavio/client-ts";
import { Link, useNavigate } from "@tanstack/react-router";
import { useWindowVirtualizer } from "@tanstack/react-virtual";
import { Fragment, type ReactNode, type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

import { locale, t } from "./i18n.ts";
import { Icon, type IconName } from "./icon.tsx";
import { usePrefs } from "./prefs.ts";

/** The shape of an item's card. */
export type Shape = "poster" | "thumb" | "square";

/** The card of an item of a kind: thumbnails for episodes and videos, squares for music. */
export function shapeOf(kind: ItemKind): Shape {
  switch (kind) {
    case ItemKind.EPISODE:
    case ItemKind.VIDEO:
    case ItemKind.MUSIC_VIDEO:
      return "thumb";
    case ItemKind.MUSIC_ALBUM:
    case ItemKind.MUSIC_ARTIST:
    case ItemKind.TRACK:
    case ItemKind.PHOTO:
    case ItemKind.PHOTO_ALBUM:
      return "square";
    default:
      return "poster";
  }
}

const aspects: Record<Shape, string> = { poster: "aspect-[2/3]", thumb: "aspect-video", square: "aspect-square" };
const widths: Record<Shape, string> = { poster: "w-poster", thumb: "w-thumbnail", square: "w-poster" };

/** The line under a card's title. */
export function subtitleOf(item: Item): string | undefined {
  switch (item.kind) {
    case ItemKind.EPISODE: {
      const n =
        item.parentIndexNumber && item.indexNumber
          ? t("item.episodeShort", { season: item.parentIndexNumber, episode: item.indexNumber })
          : item.indexNumber
            ? `E${item.indexNumber}`
            : "";
      return [item.seriesName, n].filter(Boolean).join(" · ") || undefined;
    }
    case ItemKind.SEASON:
      return item.seriesName || undefined;
    case ItemKind.MUSIC_ALBUM:
    case ItemKind.TRACK:
      return (item.albumArtists.length ? item.albumArtists : item.artists).join(", ") || undefined;
    default:
      return item.productionYear ? String(item.productionYear) : undefined;
  }
}

/**
 * How far the user watched an item, from 0 to 1; undefined when not begun.
 * A played item with a position is being watched again.
 */
export function progressOf(item: Item): number | undefined {
  const pos = item.userData?.position;
  if (!pos || !item.runtime) return undefined;
  const p = durationMs(pos) / durationMs(item.runtime);
  return p > 0 && p < 1 ? p : undefined;
}

/** The minutes left of a partly watched item. */
export function minutesLeft(item: Item): number | undefined {
  const pos = item.userData?.position;
  if (!pos || !item.runtime) return undefined;
  return Math.max(1, Math.round((durationMs(item.runtime) - durationMs(pos)) / 60_000));
}

/** An item's runtime as "1 hr 52 min", in the UI's language. */
export function runtimeOf(item: Item): string | undefined {
  if (!item.runtime) return undefined;
  const m = Math.round(durationMs(item.runtime) / 60_000);
  if (m <= 0) return undefined;
  return minutesText(m);
}

const hours = new Intl.NumberFormat([locale], { style: "unit", unit: "hour", unitDisplay: "short" });
const minutes = new Intl.NumberFormat([locale], { style: "unit", unit: "minute", unitDisplay: "short" });

/** A length of time in minutes as "1 hr 21 min", in the UI's language. */
export function minutesText(m: number): string {
  if (m < 60) return minutes.format(m);
  return m % 60 ? `${hours.format(Math.floor(m / 60))} ${minutes.format(m % 60)}` : hours.format(m / 60);
}

/** The year an item came out. */
export function yearOf(item: Item): number | undefined {
  return item.productionYear || (item.premiereDate ? timestampDate(item.premiereDate).getFullYear() : undefined);
}

/**
 * An image that fades in, over a placeholder of its final size; with none,
 * the placeholder stays, a quiet wash of fill with the icon of what
 * it shows.
 */
export function Artwork({ src, alt, icon = "movies", className }: { src?: string; alt: string; icon?: IconName; className?: string }) {
  const [loaded, setLoaded] = useState(false);
  const [failed, setFailed] = useState(false);
  return (
    <div data-art className={`relative overflow-hidden bg-fill ${className ?? ""}`}>
      {src && !failed ? (
        <img
          src={src}
          alt=""
          loading="lazy"
          decoding="async"
          onLoad={() => setLoaded(true)}
          onError={() => setFailed(true)}
          className={`absolute inset-0 h-full w-full object-cover transition-opacity duration-300 ${loaded ? "opacity-100" : "opacity-0"}`}
        />
      ) : (
        <div role={alt ? "img" : undefined} aria-label={alt || undefined} className="art-placeholder absolute inset-0 flex items-center justify-center text-text-tertiary">
          <Icon name={icon} className="h-auto w-[26%] max-w-14 opacity-60" />
        </div>
      )}
    </div>
  );
}

/** The icon of an item's kind, on its artwork's placeholder. */
export function itemIcon(kind: ItemKind): IconName {
  switch (kind) {
    case ItemKind.SERIES:
    case ItemKind.SEASON:
    case ItemKind.EPISODE:
      return "shows";
    case ItemKind.MUSIC_ARTIST:
    case ItemKind.MUSIC_ALBUM:
    case ItemKind.TRACK:
    case ItemKind.MUSIC_VIDEO:
      return "music";
    case ItemKind.AUDIOBOOK:
    case ItemKind.BOOK:
      return "books";
    case ItemKind.PHOTO_ALBUM:
    case ItemKind.PHOTO:
      return "photos";
    case ItemKind.VIDEO:
      return "homeVideos";
    case ItemKind.FOLDER:
      return "folder";
    case ItemKind.COLLECTION:
      return "collections";
    default:
      return "movies";
  }
}

/** The card of an item: poster, thumbnail or square, with watched progress and the played check. */
export function ItemCard({
  server,
  serverId,
  item,
  shape,
  fluid = false,
}: {
  server: Server;
  serverId: string;
  item: Item;
  shape?: Shape;
  /** Fills the width of a grid cell rather than the shelf's fixed width. */
  fluid?: boolean;
}) {
  const s = shape ?? shapeOf(item.kind);
  const width = s === "thumb" ? 320 : 200;
  const image =
    s === "thumb" ? thumbOf(server, item, width) : artwork(server, item, ImageKind.PRIMARY, width);
  const progress = progressOf(item);
  const subtitle = subtitleOf(item);
  const prefetch = usePrefetchItem(serverId, item.id);
  return (
    <Link
      to="/s/$serverId/item/$itemId"
      params={{ serverId, itemId: item.id }}
      {...prefetch}
      data-card
      className={`group block shrink-0 snap-start ${fluid ? "w-full" : widths[s]}`}
    >
      <div className="relative">
        <Artwork
          src={image?.url}
          alt={item.name}
          icon={itemIcon(item.kind)}
          className={`${aspects[s]} rounded-md transition group-active:opacity-80`}
        />
        {progress !== undefined && (
          <div className="absolute inset-x-2.5 bottom-2.5 h-1 overflow-hidden rounded-full bg-white/35 shadow-level1">
            <div className="h-full rounded-full bg-white" style={{ width: `${progress * 100}%` }} />
          </div>
        )}
        {item.userData?.played && (
          <span className="absolute top-1.5 right-1.5 rounded-full bg-scrim p-0.5 text-white">
            <Icon name="played" fill size={18} />
          </span>
        )}
      </div>
      <div className="mt-2 truncate type-headline">{item.name}</div>
      {subtitle && <div className="truncate type-footnote text-text-secondary">{subtitle}</div>}
    </Link>
  );
}

/** A placeholder card, while a shelf loads. */
export function CardPlaceholder({ shape = "poster" }: { shape?: Shape }) {
  return (
    <div className={`shrink-0 ${widths[shape]}`} aria-hidden>
      <div className={`${aspects[shape]} rounded-md bg-fill`} />
      <div className="mt-2 h-4 w-3/4 rounded-xs bg-fill" />
    </div>
  );
}

/**
 * A titled row of cards that scrolls sideways, with arrows at the end of
 * its title where a mouse points; a remote moves through it by focus.
 */
export function Shelf({
  title,
  badge,
  more,
  children,
}: {
  title: ReactNode;
  badge?: ReactNode;
  more?: ReactNode;
  children: ReactNode;
}) {
  const { tv } = usePrefs();
  const row = useRef<HTMLDivElement>(null);
  const [ends, setEnds] = useState({ start: true, end: true });
  useEffect(() => {
    const el = row.current;
    if (!el || tv) return;
    const update = () =>
      setEnds({ start: el.scrollLeft <= 1, end: el.scrollLeft + el.clientWidth >= el.scrollWidth - 1 });
    update();
    const ro = new ResizeObserver(update);
    ro.observe(el);
    el.addEventListener("scroll", update, { passive: true });
    return () => (ro.disconnect(), el.removeEventListener("scroll", update));
  }, [tv]);
  const scroll = (dir: number) => row.current?.scrollBy({ left: dir * row.current.clientWidth * 0.8, behavior: "smooth" });
  const arrows = !tv && !(ends.start && ends.end);
  return (
    <section className="py-3">
      <div className="mb-2 flex items-center gap-3 px-margin">
        <h2 className="truncate type-title3">{title}</h2>
        {badge}
        <div className="ml-auto flex shrink-0 items-center gap-3">
          {more && <div className="type-callout text-accent-text hover:opacity-80">{more}</div>}
          {arrows && (
            <div className="hidden gap-1 pointer-fine:flex">
              {(["back", "forward"] as const).map((dir) => (
                <button
                  key={dir}
                  type="button"
                  tabIndex={-1}
                  aria-label={dir === "back" ? t("action.scrollBack") : t("action.scrollForward")}
                  disabled={dir === "back" ? ends.start : ends.end}
                  onClick={() => scroll(dir === "back" ? -1 : 1)}
                  className="flex size-7 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background disabled:text-text-disabled disabled:hover:bg-transparent"
                >
                  <Icon name={dir} size={18} />
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
      {/* The padding leaves room for a hovered card's border, which the row would clip. */}
      <div ref={row} className={`scroll-row -mt-1 flex overflow-x-auto px-margin pt-1 pb-1 ${tv ? "gap-gutter" : gap}`}>
        {children}
      </div>
    </section>
  );
}

/** The space between cards side by side, wider than the gutter outside TV mode. */
const gap = "gap-x-[calc(var(--mavio-layout-gutter)*1.5)]";

/** A grid of cards whose columns are at least a poster wide. */
export function Grid({ shape = "poster", children }: { shape?: Shape; children: ReactNode }) {
  const { tv } = usePrefs();
  const min = shape === "thumb" ? "var(--mavio-layout-thumbnail)" : "var(--mavio-layout-poster)";
  return (
    <div className={`grid gap-y-6 px-margin ${tv ? "gap-x-gutter" : gap}`} style={{ gridTemplateColumns: `repeat(auto-fill, minmax(${min}, 1fr))` }}>
      {children}
    </div>
  );
}

/**
 * Where an element starts on the page, from which a window virtualizer
 * places its rows: again on every render and whenever the page's height
 * changes, as what is above it grows or shrinks.
 */
function usePageTop(ref: RefObject<HTMLElement | null>): number {
  const [top, setTop] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (el) setTop(el.getBoundingClientRect().top + window.scrollY);
  });
  useEffect(() => {
    const measure = () => ref.current && setTop(ref.current.getBoundingClientRect().top + window.scrollY);
    const ro = new ResizeObserver(measure);
    ro.observe(document.body);
    return () => ro.disconnect();
  }, [ref]);
  return top;
}

/**
 * A Grid of many items, only the rows scrolled into view drawn (TanStack
 * Virtual), the page scrolling them: its columns are those the grid's own
 * template makes of its width.
 */
export function VirtualGrid<T>({
  shape = "poster",
  items,
  getKey,
  children,
}: {
  shape?: Shape;
  items: T[];
  getKey: (item: T) => string;
  children: (item: T) => ReactNode;
}) {
  const { tv } = usePrefs();
  const min = shape === "thumb" ? "var(--mavio-layout-thumbnail)" : "var(--mavio-layout-poster)";
  const template = { gridTemplateColumns: `repeat(auto-fill, minmax(${min}, 1fr))` };
  const grid = `grid ${tv ? "gap-x-gutter" : gap}`;
  // An empty grid of the same template, whose tracks are the columns.
  const probe = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [columns, setColumns] = useState(1);
  useLayoutEffect(() => {
    const el = probe.current;
    if (!el) return;
    const count = () => setColumns(Math.max(1, getComputedStyle(el).gridTemplateColumns.split(" ").filter(Boolean).length));
    count();
    const ro = new ResizeObserver(count);
    ro.observe(el);
    return () => ro.disconnect();
  }, [min, tv]);
  const top = usePageTop(list);
  const virtualizer = useWindowVirtualizer({
    count: Math.ceil(items.length / columns),
    estimateSize: () => 320,
    gap: 24,
    overscan: 3,
    scrollMargin: top,
  });
  return (
    <div className="px-margin">
      <div ref={probe} aria-hidden className={grid} style={template} />
      <div ref={list} className="relative" style={{ height: virtualizer.getTotalSize() }}>
        {virtualizer.getVirtualItems().map((row) => (
          <div
            key={row.key}
            ref={virtualizer.measureElement}
            data-index={row.index}
            className={`absolute start-0 top-0 w-full ${grid}`}
            style={{ ...template, transform: `translateY(${row.start - virtualizer.options.scrollMargin}px)` }}
          >
            {items.slice(row.index * columns, (row.index + 1) * columns).map((item) => (
              <Fragment key={getKey(item)}>{children(item)}</Fragment>
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}

/** A list of many rows, only those scrolled into view drawn (TanStack Virtual), the page scrolling them. */
export function VirtualList<T>({
  items,
  getKey,
  estimate,
  gap = 0,
  children,
}: {
  items: T[];
  getKey: (item: T, index: number) => string;
  /** A row's height before it is measured. */
  estimate: number;
  gap?: number;
  children: (item: T, index: number) => ReactNode;
}) {
  const list = useRef<HTMLDivElement>(null);
  const top = usePageTop(list);
  const virtualizer = useWindowVirtualizer({
    count: items.length,
    estimateSize: () => estimate,
    gap,
    overscan: 6,
    scrollMargin: top,
    getItemKey: (i) => getKey(items[i], i),
  });
  return (
    <div ref={list} className="relative" style={{ height: virtualizer.getTotalSize() }}>
      {virtualizer.getVirtualItems().map((row) => (
        <div
          key={row.key}
          ref={virtualizer.measureElement}
          data-index={row.index}
          className="absolute start-0 top-0 w-full"
          style={{ transform: `translateY(${row.start - virtualizer.options.scrollMargin}px)` }}
        >
          {children(items[row.index], row.index)}
        </div>
      ))}
    </div>
  );
}

/** Calls onVisible when the element scrolls into view, to load the next page. */
export function LoadMore({ onVisible, active }: { onVisible: () => void; active: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el || !active) return;
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && onVisible(), {
      rootMargin: "600px",
    });
    io.observe(el);
    return () => io.disconnect();
  }, [onVisible, active]);
  return <div ref={ref} className="h-px" />;
}

/** The empty, error, offline and loading states of a screen or list. */
export function StatusView({
  icon,
  title,
  message,
  action,
}: {
  icon?: IconName;
  title: string;
  message?: string;
  action?: { label: string; onClick: () => void };
}) {
  return (
    <div className="flex flex-col items-center gap-3 px-margin py-16 text-center">
      {icon && <Icon name={icon} size={48} className="text-text-tertiary" />}
      <h2 className="type-title3">{title}</h2>
      {message && <p className="max-w-md type-body text-text-secondary">{message}</p>}
      {action && (
        <Button variant="secondary" onClick={action.onClick}>
          {action.label}
        </Button>
      )}
    </div>
  );
}

/** What shows where an address names nothing, or what it showed is no longer there. */
export function NotFoundView() {
  const navigate = useNavigate();
  return (
    <div data-page-title={t("state.notFound")}>
      <StatusView
        icon="search"
        title={t("state.notFound")}
        message={t("state.notFoundMessage")}
        action={{ label: t("nav.home"), onClick: () => void navigate({ to: "/" }) }}
      />
    </div>
  );
}

/** A button of the primary, secondary or plain kind. */
export function Button({
  variant = "primary",
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" | "plain" }) {
  const [styles, text] = {
    primary: ["bg-button hover:opacity-85", "text-on-button"],
    secondary: ["bg-fill hover:bg-fill-selected", "text-on-background"],
    plain: ["hover:tint", "text-on-background"],
  }[variant];
  // A destructive action's red takes the place of the variant's text color.
  const color = className?.split(" ").includes("text-danger") ? "" : text;
  return (
    <button
      type="button"
      {...props}
      className={`inline-flex min-h-9 items-center justify-center gap-2 rounded-md px-4 type-headline tv:min-h-11 desk:min-h-7 desk:gap-1.5 desk:px-3 transition active:opacity-80 disabled:text-text-disabled disabled:opacity-60 ${styles} ${color} ${className ?? ""}`}
    />
  );
}

/** A text field with its label. */
export function Field({
  label,
  ...props
}: React.InputHTMLAttributes<HTMLInputElement> & { label: string }) {
  return (
    <label className="flex flex-col gap-1.5">
      <span className="type-callout text-text-secondary">{label}</span>
      <input
        {...props}
        className="min-h-11 rounded-md border border-border bg-surface px-3 type-body text-on-background placeholder:text-text-tertiary focus:border-focus focus:outline-none"
      />
    </label>
  );
}

/** The screen's title, with the margin of the layout; under the row of Back it needs no space above. */
export function ScreenTitle({ children }: { children: ReactNode }) {
  return <h1 className="px-margin pt-6 pb-2 type-title1 [main:has([data-back-row])_&]:pt-0">{children}</h1>;
}

/** A page's content on its way: the activity indicator, centered in the space the page is given. */
export function Loading() {
  return (
    <div data-loading className="flex flex-1 items-center justify-center px-margin py-16">
      <Spinner />
    </div>
  );
}

/**
 * The activity indicator: eight spokes turning, in the tertiary text's
 * color. It shows only after a moment, so that what comes quickly shows
 * nothing first, and stands still for reduced motion.
 */
export function Spinner({ size = 28, className }: { size?: number; className?: string }) {
  return (
    <span
      role="status"
      aria-label={t("state.loading")}
      className={`inline-flex animate-[fade_300ms_ease-out_400ms_backwards] text-text-tertiary ${className ?? ""}`}
    >
      <svg viewBox="0 0 24 24" width={size} height={size} aria-hidden className="animate-[spinner_0.9s_steps(8)_infinite] motion-reduce:animate-none">
        {Array.from({ length: 8 }, (_, i) => (
          <rect key={i} x="11" y="2" width="2" height="6" rx="1" fill="currentColor" opacity={0.2 + (0.8 * i) / 7} transform={`rotate(${i * 45} 12 12)`} />
        ))}
      </svg>
    </span>
  );
}

/**
 * A library's name: the server creates its libraries of collections and
 * playlists named in English, which are named in the UI's language while
 * they keep that name.
 */
export function libraryName(library: Library): string {
  if (library.kind === LibraryKind.COLLECTIONS && library.name === "Collections") return t("library.collections");
  if (library.kind === LibraryKind.PLAYLISTS && library.name === "Playlists") return t("library.playlists");
  return library.name;
}

/** The icon of a library of a kind. */
export function libraryIcon(kind: LibraryKind): IconName {
  switch (kind) {
    case LibraryKind.MOVIES:
    case LibraryKind.JAV:
      return "movies";
    case LibraryKind.SHOWS:
      return "shows";
    case LibraryKind.MUSIC:
    case LibraryKind.MUSIC_VIDEOS:
      return "music";
    case LibraryKind.HOME_VIDEOS:
      return "homeVideos";
    case LibraryKind.BOOKS:
      return "books";
    case LibraryKind.PHOTOS:
      return "photos";
    case LibraryKind.COLLECTIONS:
      return "collections";
    case LibraryKind.PLAYLISTS:
      return "playlists";
    default:
      return "folder";
  }
}

/** A person's initial on a quiet fill (libs/design/components.md, Avatar). */
export function Avatar({ name, size = 32, className }: { name: string; size?: number; className?: string }) {
  return (
    <span
      aria-hidden
      className={`inline-flex shrink-0 items-center justify-center rounded-full bg-fill-selected font-semibold text-text-secondary ${className ?? ""}`}
      style={{ width: size, height: size, fontSize: size * 0.42 }}
    >
      {[...name][0]?.toUpperCase()}
    </span>
  );
}

/** A group of rows on a raised surface, as in the settings. */
export function Group({ title, footer, children }: { title?: ReactNode; footer?: ReactNode; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      {title && <h2 className="px-1 type-headline">{title}</h2>}
      <div className="flex flex-col divide-y divide-border overflow-hidden rounded-[14px] bg-surface">{children}</div>
      {footer && <p className="px-1 type-footnote text-text-secondary">{footer}</p>}
    </section>
  );
}

/** A row of a group: a label, a line under it and its control or value. */
export function Row({
  label,
  detail,
  leading,
  wrap = false,
  children,
}: {
  label: ReactNode;
  detail?: ReactNode;
  leading?: ReactNode;
  /** Wraps the line under the label rather than cutting it short. */
  wrap?: boolean;
  children?: ReactNode;
}) {
  return (
    <div className="flex min-h-13 flex-wrap items-center gap-3 px-4 py-2.5">
      {leading}
      <div className="min-w-0 flex-1">
        <div className="type-body">{label}</div>
        {detail && <div className={`type-footnote text-text-secondary ${wrap ? "break-words" : "truncate"}`}>{detail}</div>}
      </div>
      {children}
    </div>
  );
}

