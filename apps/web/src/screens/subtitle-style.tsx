// The settings of how subtitles look (docs/clients.md §6.3.36): a preview
// of a subtitle and its secondary subtitle over a picture, which devices the style applies to,
// the presets, and each part of the style, saved to the account on every
// server signed in to for this kind of device or for all of them, or kept
// by this browser alone.
import { useSignedIn } from "@mavio/client-ts";
import { AssOverride, DeviceKind, SubtitleEdge, SubtitleFont } from "@mavio/proto/mavio/user/v1/user_pb";
import { useEffect, useState } from "react";

import { Segmented, Slider, Switch } from "../controls/inputs.tsx";
import { Icon } from "../icon.tsx";
import { Select } from "../controls/select.tsx";
import { t } from "../i18n.ts";
import { setPrefs, usePrefs } from "../prefs.ts";
import {
  assChoices,
  cssColor,
  defaultLook,
  deviceKinds,
  edgeShadow,
  fontFamilies,
  hexOf,
  kindName,
  type Look,
  type Preset,
  presetOf,
  presets,
  rgbaOf,
  sameLook,
  sizeFraction,
  useAccountLooks,
  useDeviceKind,
  useSaveKindLook,
  withPreset,
} from "../subtitle-appearance.ts";
import { Group, Row } from "../ui.tsx";

const presetNames: Record<Preset, () => string> = {
  standard: () => t("subtitleStyle.presetStandard"),
  large: () => t("subtitleStyle.presetLarge"),
  highContrast: () => t("subtitleStyle.presetHighContrast"),
  boxed: () => t("subtitleStyle.presetBoxed"),
};

const fonts: { value: SubtitleFont; label: () => string }[] = [
  { value: SubtitleFont.UNSPECIFIED, label: () => t("subtitleStyle.fontSystem") },
  { value: SubtitleFont.SANS, label: () => t("subtitleStyle.fontSans") },
  { value: SubtitleFont.SERIF, label: () => t("subtitleStyle.fontSerif") },
  { value: SubtitleFont.ROUNDED, label: () => t("subtitleStyle.fontRounded") },
  { value: SubtitleFont.MONOSPACE, label: () => t("subtitleStyle.fontMonospace") },
];

const edges: { value: SubtitleEdge; label: () => string }[] = [
  { value: SubtitleEdge.UNSPECIFIED, label: () => t("subtitleStyle.edgeShadow") },
  { value: SubtitleEdge.NONE, label: () => t("subtitleStyle.edgeNone") },
  { value: SubtitleEdge.OUTLINE, label: () => t("subtitleStyle.edgeOutline") },
  { value: SubtitleEdge.DROP_SHADOW, label: () => t("subtitleStyle.edgeDropShadow") },
  { value: SubtitleEdge.RAISED, label: () => t("subtitleStyle.edgeRaised") },
  { value: SubtitleEdge.DEPRESSED, label: () => t("subtitleStyle.edgeDepressed") },
];

/** The colors offered, by their RGB, with their names. */
const colors: { rgb: string; label: () => string }[] = [
  { rgb: "FFFFFF", label: () => t("subtitleStyle.colorWhite") },
  { rgb: "FFE600", label: () => t("subtitleStyle.colorYellow") },
  { rgb: "00FFFF", label: () => t("subtitleStyle.colorCyan") },
  { rgb: "00FF00", label: () => t("subtitleStyle.colorGreen") },
  { rgb: "FF00FF", label: () => t("subtitleStyle.colorMagenta") },
  { rgb: "FF0000", label: () => t("subtitleStyle.colorRed") },
  { rgb: "0000FF", label: () => t("subtitleStyle.colorBlue") },
  { rgb: "808080", label: () => t("subtitleStyle.colorGray") },
  { rgb: "000000", label: () => t("subtitleStyle.colorBlack") },
];

const scopeNames: Record<DeviceKind, () => string> = {
  [DeviceKind.UNSPECIFIED]: () => t("subtitleStyle.scopeComputer"),
  [DeviceKind.PHONE]: () => t("subtitleStyle.scopePhone"),
  [DeviceKind.TABLET]: () => t("subtitleStyle.scopeTablet"),
  [DeviceKind.COMPUTER]: () => t("subtitleStyle.scopeComputer"),
  [DeviceKind.TV]: () => t("subtitleStyle.scopeTv"),
};

const percent = (v: number) => `${Math.round(v * 100)}%`;

/** The devices a style applies to: the devices of a kind, or this browser alone. */
type Scope = "device" | DeviceKind;

/** The subtitle style's settings, and its preview. */
export function SubtitleStyleGroups() {
  const prefs = usePrefs();
  const signedIn = useSignedIn();
  const kind = useDeviceKind();
  const account = useAccountLooks(signedIn[0]);
  const saveKinds = useSaveKindLook();
  const [picked, setPicked] = useState<DeviceKind>();
  const scope: Scope = prefs.subtitleLook ? "device" : (picked ?? kind);
  const saved = scope === "device" ? prefs.subtitleLook! : account.looks.get(scope)!.look;
  // The style shown, ahead of what is saved while a slider moves.
  const [look, setLook] = useState(saved);
  const [error, setError] = useState<string>();
  // Whether the font, colors, edge and background show.
  const [more, setMore] = useState(false);
  useEffect(() => setLook(saved), [saved]);

  const failed = (err: unknown) => setError(String(err));
  const save = (next: Look) => {
    setLook(next);
    setError(undefined);
    if (scope === "device") return setPrefs({ subtitleLook: next });
    saveKinds([scope], next).catch(failed);
  };
  // What this device draws without a style of its own: its kind's.
  const ownKindLook = account.looks.get(kind)!.look;
  // Picking a kind shows its style; this device alone starts from the
  // style it draws, its kind's, and goes back to it.
  const changeScope = (next: Scope) => {
    setError(undefined);
    setPicked(next === "device" ? undefined : next);
    setPrefs({ subtitleLook: next === "device" ? ownKindLook : undefined });
  };
  const reset = () => {
    setError(undefined);
    if (scope === "device") return save(ownKindLook);
    saveKinds([scope], undefined).catch(failed);
  };
  const resettable = scope === "device" ? !sameLook(look, ownKindLook) : account.looks.get(scope)!.chosen;
  const change = (part: Partial<Look>) => save({ ...look, ...part });
  // A slider shows its value as it moves, and saves it once let go.
  const slide = (k: keyof Look) => ({
    onChange: (v: number) => setLook((l) => ({ ...l, [k]: v })),
    onCommit: (v: number) => change({ [k]: v }),
  });
  const preset = presetOf(look);
  const custom = !look.followSystem;

  return (
    <>
      <section className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-3 px-1">
          <h2 className="type-headline">{t("subtitleStyle.title")}</h2>
          <button
            type="button"
            disabled={!resettable}
            onClick={reset}
            className="type-callout text-accent-text hover:opacity-80 disabled:text-text-disabled disabled:hover:opacity-100"
          >
            {t("subtitleStyle.reset")}
          </button>
        </div>
        <div className="flex flex-col items-center gap-4 rounded-[14px] bg-surface p-4">
          <Segmented
            value={String(scope)}
            label={t("subtitleStyle.appliesTo")}
            size="small"
            options={[
              ...deviceKinds.map((k) => ({ value: String(k), label: scopeNames[k]() })),
              { value: "device", label: t("subtitleStyle.scopeDeviceShort") },
            ]}
            onChange={(v) => {
              if (scope !== "device" && !account.loaded && signedIn.length > 0) return;
              changeScope(v === "device" ? v : (Number(v) as DeviceKind));
            }}
          />
          <Preview look={look} kind={scope === "device" ? kind : scope} />
        </div>
        <p className="px-1 type-footnote text-text-secondary">
          {error ? <span className="text-danger">{error}</span> : t("subtitleStyle.scopeHint", { kind: kindName(kind) })}
        </p>
      </section>

      <Group footer={look.followSystem ? t("subtitleStyle.followSystemBrowser") : undefined}>
        <Row label={t("subtitleStyle.followSystem")}>
          <Switch
            on={look.followSystem}
            label={t("subtitleStyle.followSystem")}
            onChange={(on) => (on ? change({ followSystem: true }) : save(withPreset(look, "standard")))}
          />
        </Row>
        {custom && (
          <Row label={t("subtitleStyle.preset")}>
            <Select
              value={preset ?? "custom"}
              label={t("subtitleStyle.preset")}
              options={[
                ...presets.map((p) => ({ value: p as string, label: presetNames[p]() })),
                ...(preset ? [] : [{ value: "custom", label: t("subtitleStyle.presetCustom") }]),
              ]}
              onChange={(p) => p !== "custom" && save(withPreset(look, p as Preset))}
            />
          </Row>
        )}
        <SliderRow label={t("subtitleStyle.size")} value={look.size} min={0.5} max={2} step={0.05} text={percent} {...slide("size")} />
        <SliderRow label={t("subtitleStyle.position")} value={look.bottomMargin} min={0} max={0.3} step={0.01} text={percent} {...slide("bottomMargin")} />
      </Group>

      {custom && (
        <Group>
          <button
            type="button"
            aria-expanded={more}
            onClick={() => setMore(!more)}
            className="flex min-h-13 w-full items-center gap-3 px-4 py-2.5 text-left hover:tint"
          >
            <span className="flex-1 type-body">{t("subtitleStyle.textBackground")}</span>
            <Icon name="expand" size={16} className={`text-text-tertiary transition-transform ${more ? "" : "-rotate-90"}`} />
          </button>
          {more && (
            <>
              <Row label={t("subtitleStyle.font")}>
                <Select
                  value={String(look.font)}
                  label={t("subtitleStyle.font")}
                  options={fonts.map((f) => ({ value: String(f.value), label: f.label() }))}
                  onChange={(v) => change({ font: Number(v) as SubtitleFont })}
                />
              </Row>
              <Row label={t("subtitleStyle.bold")}>
                <Switch on={look.bold} label={t("subtitleStyle.bold")} onChange={(bold) => change({ bold })} />
              </Row>
              <ColorRows label={t("subtitleStyle.color")} value={look.textColor} onChange={(textColor) => change({ textColor })} preview={(textColor) => setLook((l) => ({ ...l, textColor }))} />
              <Row label={t("subtitleStyle.edge")}>
                <Select
                  value={String(look.edge)}
                  label={t("subtitleStyle.edge")}
                  options={edges.map((e) => ({ value: String(e.value), label: e.label() }))}
                  onChange={(v) => change({ edge: Number(v) as SubtitleEdge })}
                />
              </Row>
              {look.edge !== SubtitleEdge.NONE && (
                <ColorRows label={t("subtitleStyle.edgeColor")} value={look.edgeColor} onChange={(edgeColor) => change({ edgeColor })} />
              )}
              <ColorRows
                label={t("subtitleStyle.background")}
                value={look.backgroundColor}
                onChange={(backgroundColor) => change({ backgroundColor })}
                preview={(backgroundColor) => setLook((l) => ({ ...l, backgroundColor }))}
              />
            </>
          )}
        </Group>
      )}

      <Group footer={t("subtitleStyle.secondaryFooter")}>
        <SliderRow label={t("subtitleStyle.secondarySize")} value={look.originalSize} min={0.5} max={1} step={0.05} text={percent} {...slide("originalSize")} />
        <ColorRows
          label={t("subtitleStyle.secondaryColor")}
          value={look.originalColor}
          onChange={(originalColor) => change({ originalColor })}
          preview={(originalColor) => setLook((l) => ({ ...l, originalColor }))}
        />
      </Group>

      <Group footer={t("subtitleStyle.assFooter")}>
        <Row label={t("subtitleStyle.ass")}>
          <Select
            value={String(look.assOverride)}
            label={t("subtitleStyle.ass")}
            options={assChoices.map((a) => ({ value: String(a.value), label: a.label() }))}
            onChange={(v) => change({ assOverride: Number(v) as AssOverride })}
          />
        </Row>
      </Group>
    </>
  );
}

/** A row of a slider with its value. */
function SliderRow({
  label,
  value,
  min,
  max,
  step,
  text,
  onChange,
  onCommit,
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  text: (v: number) => string;
  onChange: (v: number) => void;
  onCommit: (v: number) => void;
}) {
  return (
    <Row label={label}>
      <div className="flex w-40 max-w-full items-center gap-3 sm:w-56">
        <Slider value={value} min={min} max={max} step={step} label={label} valueText={text} onChange={onChange} onCommit={onCommit} className="flex-1" />
        <span className="w-12 text-right type-callout text-text-secondary tabular-nums">{text(value)}</span>
      </div>
    </Row>
  );
}

/** The rows of a #RRGGBBAA color: its color among those offered, and its opacity. */
function ColorRows({ label, value, onChange, preview }: { label: string; value: string; onChange: (c: string) => void; preview?: (c: string) => void }) {
  const [r, g, b, a] = rgbaOf(value);
  const rgb = value.slice(1, 7).toUpperCase();
  const known = colors.some((c) => c.rgb === rgb);
  return (
    <>
      <Row label={label} leading={<span className="size-5 shrink-0 rounded-full border border-border" style={{ background: cssColor(`#${rgb}FF`) }} />}>
        <Select
          value={rgb}
          label={label}
          options={[...colors.map((c) => ({ value: c.rgb, label: c.label() })), ...(known ? [] : [{ value: rgb, label: `#${rgb}` }])]}
          onChange={(v) => {
            const [nr, ng, nb] = rgbaOf(`#${v}FF`);
            onChange(hexOf(nr, ng, nb, a));
          }}
        />
      </Row>
      <SliderRow
        label={t("subtitleStyle.opacity")}
        value={a / 255}
        min={0}
        max={1}
        step={0.05}
        text={percent}
        onChange={(v) => preview?.(hexOf(r, g, b, v * 255))}
        onCommit={(v) => onChange(hexOf(r, g, b, v * 255))}
      />
    </>
  );
}

/**
 * The screen of each kind of device as the preview draws it: its shape,
 * and its bezel's width and corners in pixels.
 */
const screens: Record<DeviceKind, { ratio: number; bezel: number; radius: number }> = {
  [DeviceKind.UNSPECIFIED]: { ratio: 16 / 10, bezel: 10, radius: 14 },
  [DeviceKind.PHONE]: { ratio: 19.5 / 9, bezel: 10, radius: 34 },
  [DeviceKind.TABLET]: { ratio: 4 / 3, bezel: 16, radius: 26 },
  [DeviceKind.COMPUTER]: { ratio: 16 / 10, bezel: 10, radius: 14 },
  [DeviceKind.TV]: { ratio: 16 / 9, bezel: 6, radius: 6 },
};

/**
 * A subtitle and its secondary subtitle over a picture on the screen of a kind of device, as
 * the player draws it in look: the picture fit to the screen, and the
 * browser's own style, a white line on a dark box, when it follows the
 * system.
 */
function Preview({ look, kind }: { look: Look; kind: DeviceKind }) {
  const screen = screens[kind];
  const cue = look.followSystem
    ? { color: "white", background: "rgb(0 0 0 / 0.8)" }
    : {
        color: cssColor(look.textColor),
        background: cssColor(look.backgroundColor),
        textShadow: edgeShadow(look.edge, look.edgeColor),
        fontFamily: fontFamilies[look.font],
        fontWeight: look.bold ? 700 : 400,
      };
  return (
    <div className="w-full max-w-md">
      <div
        aria-hidden
        className="w-full bg-neutral-900 shadow-md ring-1 ring-white/10"
        style={{ aspectRatio: screen.ratio, padding: screen.bezel, borderRadius: screen.radius }}
      >
        <div
          className="flex h-full w-full items-center justify-center overflow-hidden bg-black"
          style={{ borderRadius: Math.max(screen.radius - screen.bezel, 2) }}
        >
          <div
            className={`relative aspect-video overflow-hidden bg-[linear-gradient(160deg,#3a4d63_0%,#7b6f62_45%,#c9a27a_70%,#2b2a33_100%)] [container-type:size] ${screen.ratio > 16 / 9 ? "h-full" : "w-full"}`}
          >
            <div className="absolute inset-x-[5%] flex flex-col items-center text-center leading-tight" style={{ bottom: `${look.bottomMargin * 100}%` }}>
              <span
                className="px-[0.25em] whitespace-pre-line [box-decoration-break:clone]"
                style={{ ...cue, fontSize: `${look.size * sizeFraction * 100}cqh` }}
              >
                {t("subtitleStyle.previewPrimary")}
                {"\n"}
                <span style={{ fontSize: `${look.originalSize * 100}%`, color: cssColor(look.originalColor) }}>{t("subtitleStyle.previewSecondary")}</span>
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
