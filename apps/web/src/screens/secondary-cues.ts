// The secondary subtitle (docs/clients.md §6.1): its WebVTT, fetched whole
// into a track of its own that never shows, joined to the subtitle's cues as
// they show, under them in the class secondary, which the player's
// ::cue(.secondary) rule draws in the user's style; alone at the bottom
// when the subtitle is not the browser's own, as one JASSUB draws.

/** The label of the track the joined cues show in, which no offset shifts. */
export const joinedLabel = "mavio-secondary";

// A track added with addTextTrack cannot be taken away: each video keeps one.
const joinedTracks = new WeakMap<HTMLVideoElement, TextTrack>();

function joinedTrack(v: HTMLVideoElement): TextTrack {
  let track = joinedTracks.get(v);
  if (!track) {
    track = v.addTextTrack("subtitles", joinedLabel);
    joinedTracks.set(v, track);
  }
  return track;
}

/** The text of a track's cues showing now, a line or more each. */
function activeText(track: TextTrack): { text: string; end: number } {
  let text = "";
  let end = Infinity;
  for (const cue of track.activeCues ?? []) {
    if (!(cue instanceof VTTCue) || !cue.text) continue;
    text += (text ? "\n" : "") + cue.text;
    end = Math.min(end, cue.endTime);
  }
  return { text, end };
}

/**
 * Shows the secondary subtitle at url under the subtitle of v until the
 * function returned is called; place puts a cue where the subtitles stand.
 */
export function showSecondary(v: HTMLVideoElement, url: string, place: (cue: VTTCue) => void): () => void {
  const source = document.createElement("track");
  source.kind = "metadata";
  source.src = url;
  source.dataset.secondary = "";
  v.appendChild(source);
  source.track.mode = "hidden";
  const joined = joinedTrack(v);
  joined.mode = "showing";
  // The subtitle's tracks, hidden so that only the joined cues show.
  const hidden = new Set<TextTrack>();
  let cue: VTTCue | undefined;
  let shown = "";

  const isPrimary = (t: TextTrack) => t !== joined && t !== source.track && (t.kind === "subtitles" || t.kind === "captions");
  const update = () => {
    for (const t of v.textTracks) {
      if (isPrimary(t) && t.mode === "showing") {
        t.mode = "hidden";
        hidden.add(t);
      }
    }
    let primary = "";
    let end = Infinity;
    for (const t of hidden) {
      if (t.mode !== "hidden") continue;
      const a = activeText(t);
      if (!a.text) continue;
      primary += (primary ? "\n" : "") + a.text;
      end = Math.min(end, a.end);
    }
    const secondary = activeText(source.track);
    end = Math.min(end, secondary.end);
    const lines = [primary, secondary.text && `<c.secondary>${secondary.text}</c>`].filter(Boolean);
    const text = lines.join("\n");
    const key = `${text}@${end}`;
    if (key === shown) return;
    shown = key;
    if (cue) joined.removeCue(cue);
    cue = undefined;
    if (!text || !Number.isFinite(end)) return;
    cue = new VTTCue(Math.max(v.currentTime - 0.05, 0), end, text);
    place(cue);
    joined.addCue(cue);
  };

  const watched = new Set<TextTrack>();
  const watch = () => {
    for (const t of v.textTracks) {
      if (t === joined || watched.has(t)) continue;
      watched.add(t);
      t.addEventListener("cuechange", update);
    }
    update();
  };
  watch();
  v.textTracks.addEventListener("addtrack", watch);
  v.textTracks.addEventListener("change", update);
  v.addEventListener("timeupdate", update);
  v.addEventListener("seeked", update);

  return () => {
    v.textTracks.removeEventListener("addtrack", watch);
    v.textTracks.removeEventListener("change", update);
    v.removeEventListener("timeupdate", update);
    v.removeEventListener("seeked", update);
    for (const t of watched) t.removeEventListener("cuechange", update);
    if (cue) joined.removeCue(cue);
    joined.mode = "disabled";
    for (const t of hidden) if (t.mode === "hidden") t.mode = "showing";
    source.remove();
  };
}
