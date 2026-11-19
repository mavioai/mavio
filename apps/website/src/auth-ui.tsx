// The pages of signing in, as the web UI's sign-in screen (docs/clients.md
// §4.1): a card of glass on a sky of stickers, the wordmark above its
// title, labeled fields and buttons as wide as the card.
import { sky, stickers } from "@mavio/design/sky";
import { type ReactNode, type RefObject, useEffect, useRef } from "react";

import { authClient } from "./lib/auth-client.ts";
import { useT } from "./lib/locale.tsx";
import { Wordmark } from "./logo.tsx";
import { Avatar, Icon, type IconName, LanguageSelect } from "./ui.tsx";

/** Whether the page shows dark: the system's theme, as styles.css follows. */
function isDark(): boolean {
  return matchMedia("(prefers-color-scheme: dark)").matches;
}

type Painter = (g: CanvasRenderingContext2D, w: number, h: number, t: number, dark: boolean) => void;

/** Draws the sky of sky.json at time t, w by h CSS pixels, once its stickers' images are given. */
function skyPainter(images: ReadonlyMap<string, HTMLImageElement>): Painter {
  return (g, w, h, t, dark) => {
    const u = Math.min(w, h);
    const bg = g.createLinearGradient(0, 0, 0, h);
    const [top, bottom] = dark ? sky.sky.dark : sky.sky.light;
    bg.addColorStop(0, top);
    bg.addColorStop(1, bottom);
    g.fillStyle = bg;
    g.fillRect(0, 0, w, h);
    g.fillStyle = dark ? sky.cloud.dark : sky.cloud.light;
    for (const c of sky.clouds) {
      const cx = ((((c.x + t * c.speed) % 1) + 1) % 1) * 1.4 * w - 0.2 * w;
      const cy = c.y * h;
      const s = c.size * u;
      g.beginPath();
      for (const p of sky.cloud.puffs) {
        const x = cx + p.dx * s;
        const y = cy + p.dy * s;
        g.moveTo(x + p.r * s, y);
        g.arc(x, y, p.r * s, 0, 2 * Math.PI);
      }
      g.fill();
    }
    if (dark) {
      const side = sky.starSize * u;
      g.fillStyle = sky.star;
      for (const s of sky.stars) {
        g.globalAlpha = 0.3 + 0.5 * Math.abs(Math.sin(t + s.phase));
        g.fillRect(s.x * w - side / 2, s.y * h - side / 2, side, side);
      }
      g.globalAlpha = 1;
    }
    for (const s of sky.stickers) {
      const img = images.get(s.kind);
      if (!img?.complete || !img.naturalWidth) continue;
      const size = s.size * u;
      g.save();
      g.translate(s.x * w, s.y * h + sky.bob * u * Math.sin(t * s.speed + s.phase));
      g.rotate(s.rotation + sky.sway * Math.sin(0.8 * t * s.speed + s.phase));
      g.drawImage(img, -size / 2, -size / 2, size, size);
      g.restore();
    }
  };
}

/**
 * Keeps a canvas painted with the sky: sized to its box at the screen's
 * density, animated while the page shows unless motion is reduced (then
 * still, at sky.still), and painted again when the theme changes.
 */
function useSky(canvas: RefObject<HTMLCanvasElement | null>, isDark: () => boolean) {
  useEffect(() => {
    const cv = canvas.current;
    const g = cv?.getContext("2d");
    if (!cv || !g) return;
    const images = new Map<string, HTMLImageElement>();
    for (const [kind, svg] of Object.entries(stickers)) {
      const img = new Image();
      img.onload = () => paint();
      img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
      images.set(kind, img);
    }
    const draw = skyPainter(images);
    const reduce = matchMedia("(prefers-reduced-motion: reduce)");
    const scheme = matchMedia("(prefers-color-scheme: dark)");
    let w = 0;
    let h = 0;
    let t = sky.still;
    let last = 0;
    let frame = 0;
    let dark = isDark();

    function paint() {
      if (!w || !h || !g) return;
      const dpr = Math.min(2, devicePixelRatio || 1);
      g.setTransform(dpr, 0, 0, dpr, 0, 0);
      draw(g, w, h, reduce.matches ? sky.still : t, dark);
    }
    const tick = (now: number) => {
      // A frame after a pause moves on by one frame, not by the pause.
      t += last ? Math.min(0.1, (now - last) / 1000) : 0;
      last = now;
      paint();
      frame = requestAnimationFrame(tick);
    };
    const run = () => {
      cancelAnimationFrame(frame);
      frame = 0;
      last = 0;
      if (!reduce.matches && document.visibilityState === "visible") frame = requestAnimationFrame(tick);
      else paint();
    };
    const resize = () => {
      const r = cv.getBoundingClientRect();
      const dpr = Math.min(2, devicePixelRatio || 1);
      w = r.width;
      h = r.height;
      cv.width = Math.max(1, Math.round(w * dpr));
      cv.height = Math.max(1, Math.round(h * dpr));
      paint();
    };
    const retheme = () => {
      dark = isDark();
      paint();
    };
    const sizes = new ResizeObserver(resize);
    sizes.observe(cv);
    const themes = new MutationObserver(retheme);
    themes.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    scheme.addEventListener("change", retheme);
    reduce.addEventListener("change", run);
    document.addEventListener("visibilitychange", run);
    resize();
    run();
    return () => {
      cancelAnimationFrame(frame);
      sizes.disconnect();
      themes.disconnect();
      scheme.removeEventListener("change", retheme);
      reduce.removeEventListener("change", run);
      document.removeEventListener("visibilitychange", run);
      for (const img of images.values()) img.onload = null;
    };
  }, [canvas, isDark]);
}

/**
 * The screen behind the card, and the front page's (libs/design/stickers/sky.json):
 * a sky of cartoon stickers bobbing and swaying among drifting clouds, with
 * stars in the dark.
 */
export function StickerSky() {
  const canvas = useRef<HTMLCanvasElement>(null);
  useSky(canvas, isDark);
  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 overflow-hidden">
      <canvas ref={canvas} className="absolute inset-0 size-full" />
    </div>
  );
}

/**
 * A page of signing in: the card on the sky of stickers, with the
 * wordmark and the language, a back link, the title and the line under it
 * above its content.
 */
export function AuthScreen({ title, subtitle, onBack, wide = false, children }: { title: ReactNode; subtitle?: ReactNode; onBack?: () => void; wide?: boolean; children: ReactNode }) {
  const t = useT();
  return (
    <div className="relative flex min-h-dvh items-center justify-center overflow-hidden bg-background px-4 py-10">
      <StickerSky />
      <main
        className={`relative flex w-full flex-col gap-[22px] rounded-[26px] border border-(--signin-separator) bg-(--signin-card) px-6 pt-8 pb-7 shadow-(--signin-shadow) backdrop-blur-[40px] backdrop-saturate-150 sm:px-10 sm:pt-10 sm:pb-[34px] ${wide ? "max-w-[520px]" : "max-w-[460px]"}`}
      >
        <div className="flex items-center justify-between gap-3">
          <a href="/" aria-label="Mavio">
            <Wordmark height={26} />
          </a>
          <LanguageSelect />
        </div>
        {onBack && (
          <button type="button" onClick={onBack} className="-ml-1 inline-flex items-center gap-0.5 self-start text-[15px] text-accent-text hover:opacity-80">
            <Icon name="back" size={18} />
            {t("site.action.back")}
          </button>
        )}
        <div className="flex flex-col gap-1.5">
          <h1 className="text-[28px] leading-[34px] font-bold tracking-[-0.01em] [overflow-wrap:anywhere]">{title}</h1>
          {subtitle && <p className="text-[15px] leading-[22px] text-text-secondary [overflow-wrap:anywhere]">{subtitle}</p>}
        </div>
        {children}
      </main>
    </div>
  );
}

/** A form of a card's fields and buttons. */
export function AuthForm({ onSubmit, children }: { onSubmit: (form: FormData, el: HTMLFormElement) => void; children: ReactNode }) {
  return (
    <form
      className="flex flex-col gap-[18px]"
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(new FormData(e.currentTarget), e.currentTarget);
      }}
    >
      {children}
    </form>
  );
}

/** A field of a card, labeled above, with what sits at the end of its label. */
export function AuthField({ label, aside, className, ...props }: React.InputHTMLAttributes<HTMLInputElement> & { label: string; aside?: ReactNode }) {
  return (
    <label className="flex flex-col gap-2">
      <span className="flex items-baseline justify-between gap-3 text-[13px] font-semibold text-text-secondary">
        {label}
        {aside}
      </span>
      <input
        {...props}
        className={`h-11 rounded-[10px] border border-(--signin-separator) bg-(--signin-field) px-3.5 text-[15px] text-on-background placeholder:text-text-tertiary focus:border-accent focus:ring-1 focus:ring-accent focus:outline-none focus-visible:outline-none ${className ?? ""}`}
      />
    </label>
  );
}

/** The classes of a button of a card, as wide as it, for a link that looks as one. */
export function actionClass(variant: "primary" | "secondary" = "primary"): string {
  const styles = variant === "primary" ? "bg-button text-on-button hover:opacity-90" : "bg-fill text-on-background hover:bg-fill-selected";
  return `inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-[12px] px-5 text-[16px] font-semibold transition active:opacity-80 disabled:opacity-50 ${styles}`;
}

/** A button of a card, as wide as it. */
export function Action({ variant = "primary", icon, className, children, ...props }: React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary"; icon?: IconName }) {
  return (
    <button type="button" {...props} className={`${actionClass(variant)} ${className ?? ""}`}>
      {icon && <Icon name={icon} size={18} />}
      {children}
    </button>
  );
}

/** A line between ways of going on, broken by "or". */
export function Or() {
  const t = useT();
  return (
    <div className="flex w-full items-center gap-3 text-[13px] text-text-tertiary">
      <span className="h-px flex-1 bg-(--signin-separator)" />
      {t("site.or")}
      <span className="h-px flex-1 bg-(--signin-separator)" />
    </div>
  );
}

/** The card's body text. */
export function AuthText({ children }: { children: ReactNode }) {
  return <p className="text-[15px] leading-[22px] text-text-secondary [overflow-wrap:anywhere]">{children}</p>;
}

/** The line at the foot of a card, such as the way to the other of signing in and up. */
export function AuthFoot({ children }: { children: ReactNode }) {
  return <p className="text-center text-[14px] text-text-secondary">{children}</p>;
}

/** A link of a card, in the accent's text color. */
export const authLink = "font-semibold text-accent-text hover:underline";

/** A notice of a card: what went wrong, or what happened. */
export function Notice({ tone = "danger", children }: { tone?: "danger" | "success"; children?: ReactNode }) {
  if (!children) return null;
  return (
    <p role={tone === "danger" ? "alert" : "status"} className={`flex items-start gap-2 text-[14px] leading-5 ${tone === "danger" ? "text-danger" : "text-success"}`}>
      <Icon name={tone === "danger" ? "error" : "check"} size={18} className="mt-px shrink-0" />
      <span className="[overflow-wrap:anywhere]">{children}</span>
    </p>
  );
}

/** The account being signed in, with a link to sign in another. */
export function SignedInAs({ me }: { me: { name: string; email: string; username?: string | null } }) {
  const t = useT();
  // A managed account's e-mail address is a placeholder, never shown.
  const email = me.email.startsWith("managed:") ? undefined : me.email;
  const detail = me.username && me.username !== me.name ? `@${me.username}` : email;
  const switchAccount = async () => {
    const back = window.location.pathname + window.location.search;
    await authClient.signOut();
    window.location.href = `/sign-in?${new URLSearchParams({ next: back })}`;
  };
  return (
    <div className="flex items-center gap-3 rounded-[12px] border border-(--signin-separator) bg-(--signin-field) px-3.5 py-3">
      <Avatar name={me.name || me.username || "?"} size={36} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-[15px] font-semibold">{me.name || me.username}</span>
        {detail && <span className="truncate text-[13px] text-text-secondary">{detail}</span>}
      </span>
      <button type="button" className="shrink-0 text-[13px] font-semibold text-accent-text hover:underline" onClick={() => void switchAccount()}>
        {t("site.authorize.different")}
      </button>
    </div>
  );
}
