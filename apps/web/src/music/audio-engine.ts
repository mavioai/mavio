// Dual-deck Web Audio API playback engine (docs/music.md §6.1):
// gapless/smart crossfade between decks, EBU R128 loudness normalization,
// 10-band peaking equalizer with presets, real-time spectrum AnalyserNode,
// and CUE [start, end] track slicing.
import { loudnessGainLinear } from "@mavio/client-ts";

export const EQ_BANDS = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000] as const;

export const EQ_PRESETS: Record<string, { label: string; gains: number[] }> = {
  flat: { label: "Flat", gains: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0] },
  bassBoost: { label: "Bass Boost", gains: [5, 4.5, 3.5, 2, 0.5, 0, 0, 0.5, 1, 1] },
  vocal: { label: "Vocal", gains: [-1.5, -1, 0, 1.5, 3.5, 4, 3, 1.5, 0, -1] },
  lateNight: { label: "Late Night", gains: [-3, -2, -1, 1, 2, 2, 1, 0, -1.5, -2.5] },
  electronic: { label: "Electronic", gains: [4.5, 3.5, 1.5, 0, -1, 1, 2.5, 3.5, 4, 3.5] },
  acoustic: { label: "Acoustic", gains: [1.5, 1, 0.5, 1, 1.5, 1, 1.5, 2.5, 2, 1] },
};

export interface LoadTrackOptions {
  loudnessLufs?: number;
  cueStartSec?: number;
  cueEndSec?: number;
  startAtSec?: number;
  crossfadeSec?: number;
  /** Smart fade-in timestamp (seconds) from AudioAnalysis.FadeIn. */
  fadeInSec?: number;
  /** Smart fade-out timestamp (seconds) from AudioAnalysis.FadeOut. */
  fadeOutSec?: number;
  autoplay?: boolean;
}

function isCorsSafeAudioUrl(raw: string): boolean {
  if (typeof window === "undefined") return true;
  try {
    const u = new URL(raw, window.location.href);
    if (u.origin === window.location.origin) return true;
    // Mavio server /music/stream/ and /media/ endpoints emit Access-Control-Allow-Origin: *.
    if (u.pathname.startsWith("/music/stream/") || u.pathname.startsWith("/media/")) return true;
    return false;
  } catch {
    return false;
  }
}

export interface EngineCallbacks {
  onTimeUpdate: (positionMs: number, durationMs: number) => void;
  onBufferUpdate?: (bufferedRatio: number, buffering: boolean) => void;
  onPlayState: (playing: boolean) => void;
  onEnded: () => void;
  onError: (message: string) => void;
}

interface Deck {
  el: HTMLAudioElement;
  source?: MediaElementAudioSourceNode;
  gain?: GainNode;
  cueStartSec: number;
  cueEndSec: number;
  fadeOutSec: number;
  loudnessLufs?: number;
  preloadedUrl?: string;
  /** Generation token matching MusicAudioEngine.loadGen when this deck owns the active track. */
  gen: number;
  /** Last reported relative position (seconds) to detect active playback progress. */
  lastPosSec: number;
  /** Pending crossfade cleanup timer, cancelled whenever this deck is reused. */
  fadeTimer?: number;
}

export class MusicAudioEngine {
  private ctx?: AudioContext;
  private decks: [Deck, Deck];
  private active = 0;
  private loadGen = 0;
  private eqFilters: BiquadFilterNode[] = [];
  private masterGain?: GainNode;
  private analyser?: AnalyserNode;
  private eqGains: number[] = [...EQ_PRESETS.flat.gains];
  private volume = 0.9;
  private muted = false;
  private loudnessEnabled = true;
  private loopEnabled = false;
  private smartCrossfadeSec = 0;
  private callbacks: EngineCallbacks;
  private endedGuard = false;
  private buffering = false;
  private tickTimer?: number;

  constructor(callbacks: EngineCallbacks) {
    this.callbacks = callbacks;
    this.decks = [this.createDeck(0), this.createDeck(1)];
  }

  private isLiveDeck(idx: number, deck: Deck): boolean {
    return this.active === idx && deck.gen === this.loadGen;
  }

  private clearFadeTimer(deck: Deck) {
    if (deck.fadeTimer !== undefined) {
      window.clearTimeout(deck.fadeTimer);
      deck.fadeTimer = undefined;
    }
  }

  private emitBuffer(idx: number, deck: Deck, nextBuffering?: boolean) {
    if (!this.isLiveDeck(idx, deck)) return;
    if (nextBuffering !== undefined) this.buffering = nextBuffering;
    const el = deck.el;
    const cueStart = deck.cueStartSec;
    const cueEnd = deck.cueEndSec;
    const dur =
      cueEnd > cueStart
        ? cueEnd - cueStart
        : Number.isFinite(el.duration) && el.duration > 0
          ? el.duration
          : 0;
    let ratio = 0;
    if (dur > 0 && el.buffered.length > 0) {
      const cur = el.currentTime;
      let bestEnd = 0;
      for (let i = 0; i < el.buffered.length; i++) {
        const s = el.buffered.start(i);
        const e = el.buffered.end(i);
        // Only count the contiguous range covering the playhead; ignore far-ahead
        // tail metadata probes (e.g. FLAC/MP4 seek table) so bufferedRatio never
        // flashes to 100% before offset 0 has buffered.
        if (s <= cur + 0.5 && e > bestEnd) {
          bestEnd = e;
        }
      }
      if (bestEnd > cueStart) {
        ratio = Math.max(0, Math.min(1, (bestEnd - cueStart) / dur));
      }
    }
    this.callbacks.onBufferUpdate?.(ratio, this.buffering);
  }

  private startTick() {
    if (this.tickTimer !== undefined || typeof window === "undefined") return;
    this.tickTimer = window.setInterval(() => {
      const idx = this.active;
      const deck = this.decks[idx]!;
      if (!this.isLiveDeck(idx, deck)) {
        this.stopTick();
        return;
      }
      const el = deck.el;
      if (el.paused) return;
      const cueStart = deck.cueStartSec;
      const cueEnd = deck.cueEndSec;
      if (cueEnd > cueStart && el.currentTime >= cueEnd - 0.05) {
        if (!this.endedGuard) {
          this.endedGuard = true;
          el.pause();
          this.callbacks.onEnded();
        }
        return;
      }
      const relPos = Math.max(0, el.currentTime - cueStart);
      const rawDur =
        cueEnd > cueStart
          ? cueEnd - cueStart
          : Number.isFinite(el.duration) && el.duration > 0
            ? el.duration
            : 0;
      if (this.buffering && el.readyState >= 3 && relPos > deck.lastPosSec + 0.02) {
        this.emitBuffer(idx, deck, false);
      }
      deck.lastPosSec = relPos;
      this.callbacks.onTimeUpdate(relPos * 1000, rawDur * 1000);

      // Early transition trigger for smart crossfade / gapless preloaded handoff:
      // - When Crossfade is OFF (smartCrossfadeSec <= 0.1), NEVER cut early at
      //   fadeOutSec (quiet intros/outros must play intact); only fire 120ms
      //   before end if the standby deck is already buffered for gapless handoff.
      // - When Crossfade is ON, clamp fadeOutSec within [rawDur - xfade - 3, rawDur - xfade]
      //   so a long quiet outro is never prematurely chopped.
      if (!this.loopEnabled && !this.endedGuard && rawDur > 5) {
        const standby = this.decks[idx === 0 ? 1 : 0]!;
        const hasStandbyReady = !!standby.preloadedUrl && standby.el.readyState >= 2;
        let triggerAt = rawDur;
        if (this.smartCrossfadeSec > 0.1 && rawDur > this.smartCrossfadeSec + 2) {
          const baseTrigger = rawDur - this.smartCrossfadeSec;
          if (deck.fadeOutSec > 1 && deck.fadeOutSec < baseTrigger) {
            triggerAt = Math.max(baseTrigger - 3, deck.fadeOutSec);
          } else {
            triggerAt = baseTrigger;
          }
        } else if (hasStandbyReady) {
          triggerAt = rawDur - 0.12;
        }
        if (triggerAt < rawDur && relPos >= triggerAt) {
          this.endedGuard = true;
          this.callbacks.onEnded();
        }
      }
    }, 50);
  }

  private stopTick() {
    if (this.tickTimer !== undefined && typeof window !== "undefined") {
      window.clearInterval(this.tickTimer);
      this.tickTimer = undefined;
    }
  }

  private createDeck(idx: number): Deck {
    const el = new Audio();
    el.preload = "auto";
    el.crossOrigin = "anonymous";
    const deck: Deck = { el, cueStartSec: 0, cueEndSec: 0, fadeOutSec: 0, gen: -1, lastPosSec: 0 };

    el.addEventListener("timeupdate", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      const cueStart = deck.cueStartSec;
      const cueEnd = deck.cueEndSec;
      if (cueEnd > cueStart && el.currentTime >= cueEnd - 0.05) {
        if (!this.endedGuard) {
          this.endedGuard = true;
          el.pause();
          this.callbacks.onEnded();
        }
        return;
      }
      const relPos = Math.max(0, el.currentTime - cueStart);
      const rawDur =
        cueEnd > cueStart
          ? cueEnd - cueStart
          : Number.isFinite(el.duration) && el.duration > 0
            ? el.duration
            : 0;
      const advancing = !el.paused && el.readyState >= 3 && relPos > deck.lastPosSec + 0.02;
      deck.lastPosSec = relPos;
      this.callbacks.onTimeUpdate(relPos * 1000, rawDur * 1000);
      this.emitBuffer(idx, deck, advancing ? false : undefined);
    });

    el.addEventListener("progress", () => this.emitBuffer(idx, deck));
    el.addEventListener("loadedmetadata", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      const cueStart = deck.cueStartSec;
      const cueEnd = deck.cueEndSec;
      const rawDur =
        cueEnd > cueStart
          ? cueEnd - cueStart
          : Number.isFinite(el.duration) && el.duration > 0
            ? el.duration
            : 0;
      if (rawDur > 0) {
        this.callbacks.onTimeUpdate(Math.max(0, el.currentTime - cueStart) * 1000, rawDur * 1000);
      }
      this.emitBuffer(idx, deck);
    });
    el.addEventListener("loadeddata", () => this.emitBuffer(idx, deck));
    el.addEventListener("seeked", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      deck.lastPosSec = Math.max(0, el.currentTime - deck.cueStartSec);
      this.emitBuffer(idx, deck, el.readyState >= 3 ? false : undefined);
    });
    el.addEventListener("canplay", () => {
      if (el.readyState >= 3) this.emitBuffer(idx, deck, false);
    });
    el.addEventListener("canplaythrough", () => {
      if (el.readyState >= 3) this.emitBuffer(idx, deck, false);
    });
    el.addEventListener("waiting", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      if (!el.paused && el.readyState < 3) {
        this.emitBuffer(idx, deck, true);
      }
    });
    // Chrome fires `stalled` routinely during normal HTTP Range streaming even while
    // seconds of audio remain buffered ahead; only flag buffering if we actually lack
    // the current frame (readyState < HAVE_CURRENT_DATA).
    el.addEventListener("stalled", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      if (!el.paused && el.readyState < 2) {
        this.emitBuffer(idx, deck, true);
      }
    });

    el.addEventListener("playing", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      this.emitBuffer(idx, deck, false);
      this.callbacks.onPlayState(true);
      this.startTick();
    });
    el.addEventListener("play", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      this.callbacks.onPlayState(true);
      this.startTick();
    });
    el.addEventListener("pause", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      // A queued pause task from prepareTrackSwitch() can fire on the next
      // macrotask after loadTrack() already called play() synchronously (e.g.
      // on a prefetch hit). Ignore it if playback has already resumed.
      if (!el.paused) return;
      this.emitBuffer(idx, deck, false);
      this.callbacks.onPlayState(false);
      this.stopTick();
    });
    el.addEventListener("ended", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      if (!this.endedGuard) {
        this.endedGuard = true;
        this.stopTick();
        this.callbacks.onEnded();
      }
    });
    el.addEventListener("error", () => {
      if (!this.isLiveDeck(idx, deck)) return;
      this.emitBuffer(idx, deck, false);
      this.stopTick();
      this.callbacks.onPlayState(false);
      this.callbacks.onError(el.error?.message || "Audio playback failed");
    });
    return deck;
  }

  private ensureAudioGraph() {
    if (this.ctx || typeof window === "undefined") return;
    const AudioCtx = window.AudioContext || (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!AudioCtx) return;
    try {
      // "playback" requests a larger audio ring buffer so UI/WebGL work never causes audio underruns.
      const ctx = new AudioCtx({ latencyHint: "playback" });
      this.ctx = ctx;

      const filters = EQ_BANDS.map((freq, i) => {
        const f = ctx.createBiquadFilter();
        f.type = i === 0 ? "lowshelf" : i === EQ_BANDS.length - 1 ? "highshelf" : "peaking";
        f.frequency.value = freq;
        f.Q.value = 1.2;
        f.gain.value = this.eqGains[i] ?? 0;
        return f;
      });
      for (let i = 0; i < filters.length - 1; i++) {
        filters[i]!.connect(filters[i + 1]!);
      }
      this.eqFilters = filters;

      const master = ctx.createGain();
      master.gain.value = this.muted ? 0 : this.volume;
      this.masterGain = master;

      const analyser = ctx.createAnalyser();
      analyser.fftSize = 128;
      analyser.smoothingTimeConstant = 0.78;
      this.analyser = analyser;

      filters[filters.length - 1]!.connect(master);
      master.connect(analyser);
      analyser.connect(ctx.destination);

      for (const deck of this.decks) {
        deck.source = ctx.createMediaElementSource(deck.el);
        deck.gain = ctx.createGain();
        deck.gain.gain.value = 1;
        deck.source.connect(deck.gain);
        deck.gain.connect(filters[0]!);
      }
    } catch {
      // Fallback: plain HTMLAudioElement playback without Web Audio graph.
      this.ctx = undefined;
    }
  }

  private targetGain(lufs?: number): number {
    if (!this.loudnessEnabled) return 1;
    return loudnessGainLinear(lufs, -14);
  }

  /**
   * Call synchronously the moment a track switch begins (before any async URL
   * resolution). Invalidates the outgoing deck's generation so stale timeupdate /
   * progress / buffering events can never overwrite the new track's clock at 0:00,
   * and immediately silences the outgoing deck unless a natural crossfade is active.
   */
  prepareTrackSwitch(keepCrossfadeAudio = false) {
    this.loadGen++;
    this.stopTick();
    this.endedGuard = false;
    this.buffering = true;

    for (let i = 0; i < this.decks.length; i++) {
      const d = this.decks[i]!;
      this.clearFadeTimer(d);
      if (keepCrossfadeAudio && i === this.active && !d.el.paused && d.el.src !== "") {
        // Outgoing deck stays audible until loadTrack ramps it down, but its gen is stale
        // so it will never emit clock/buffer events.
        continue;
      }
      d.el.pause();
    }
  }

  /**
   * Pre-warms the inactive standby deck with the upcoming track's URL so
   * gapless / smart-crossfade transitions start instantaneously without waiting
   * for a fresh network open + decoder warm-up.
   */
  preloadNext(url: string) {
    if (!url || typeof window === "undefined") return;
    const standbyIdx = this.active === 0 ? 1 : 0;
    const standby = this.decks[standbyIdx]!;
    if (standby.fadeTimer !== undefined || !standby.el.paused) return;
    if (standby.preloadedUrl === url) return;
    standby.gen = -1;
    standby.preloadedUrl = url;
    standby.el.crossOrigin = isCorsSafeAudioUrl(url) ? "anonymous" : null;
    standby.el.src = url;
    standby.el.load();
  }

  /**
   * Sets the preferred smart crossfade duration (seconds) so the tick loop can
   * trigger early transitions cleanly when no explicit fadeOutSec is available.
   */
  setCrossfadeSec(sec: number) {
    this.smartCrossfadeSec = Math.max(0, Math.min(12, sec));
  }

  async loadTrack(url: string, opts: LoadTrackOptions = {}) {
    const gen = ++this.loadGen;
    const corsSafe = isCorsSafeAudioUrl(url);
    if (corsSafe) {
      this.ensureAudioGraph();
    }
    if (this.ctx?.state === "suspended") {
      try {
        await this.ctx.resume();
      } catch {
        // Ignore autoplay resume errors; user gesture will resume.
      }
    }
    if (gen !== this.loadGen) return;

    const crossfade = Math.max(0, Math.min(12, opts.crossfadeSec ?? 0));
    const prevIdx = this.active;
    const prevDeck = this.decks[prevIdx]!;
    const standbyIdx = prevIdx === 0 ? 1 : 0;
    const standbyDeck = this.decks[standbyIdx]!;
    const standbyHit = standbyDeck.preloadedUrl === url && standbyDeck.el.readyState >= 2;
    const useSwap = standbyHit || (crossfade > 0.1 && !prevDeck.el.paused && prevDeck.el.src !== "");
    const nextIdx = useSwap ? standbyIdx : prevIdx;
    const nextDeck = this.decks[nextIdx]!;

    this.stopTick();
    this.clearFadeTimer(nextDeck);
    // Pause and detach before marking nextDeck live so pause/emptied events
    // from the outgoing source can never fire under the new generation.
    nextDeck.gen = -1;
    if (!standbyHit) {
      nextDeck.el.pause();
    }

    this.active = nextIdx;
    this.endedGuard = false;
    this.buffering = !standbyHit;

    nextDeck.gen = gen;
    nextDeck.lastPosSec = 0;
    nextDeck.cueStartSec = Math.max(0, opts.cueStartSec ?? 0);
    nextDeck.cueEndSec = Math.max(0, opts.cueEndSec ?? 0);
    nextDeck.fadeOutSec = Math.max(0, opts.fadeOutSec ?? 0);
    nextDeck.loudnessLufs = opts.loudnessLufs;
    nextDeck.preloadedUrl = undefined;
    // Use native seamless HTMLAudioElement looping for non-CUE Repeat One tracks.
    nextDeck.el.loop = this.loopEnabled && nextDeck.cueEndSec <= nextDeck.cueStartSec;
    for (let i = 0; i < this.decks.length; i++) {
      if (i !== nextIdx) this.decks[i]!.el.loop = false;
    }

    const targetGain = this.targetGain(opts.loudnessLufs);

    if (useSwap && crossfade > 0.1 && !prevDeck.el.paused && this.ctx && prevDeck.gain && nextDeck.gain) {
      this.clearFadeTimer(prevDeck);
      const now = this.ctx.currentTime;
      prevDeck.gain.gain.cancelScheduledValues(now);
      prevDeck.gain.gain.setValueAtTime(prevDeck.gain.gain.value, now);
      prevDeck.gain.gain.linearRampToValueAtTime(0, now + crossfade);
      prevDeck.fadeTimer = window.setTimeout(() => {
        prevDeck.fadeTimer = undefined;
        if (this.active !== prevIdx) {
          prevDeck.el.pause();
          prevDeck.el.removeAttribute("src");
          prevDeck.el.load();
        }
      }, Math.round(crossfade * 1000) + 120);

      nextDeck.gain.gain.cancelScheduledValues(now);
      nextDeck.gain.gain.setValueAtTime(0.001, now);
      nextDeck.gain.gain.linearRampToValueAtTime(targetGain, now + crossfade);
    } else {
      for (let i = 0; i < this.decks.length; i++) {
        if (i !== nextIdx) {
          this.clearFadeTimer(this.decks[i]!);
          this.decks[i]!.el.pause();
        }
      }
      if (this.ctx && nextDeck.gain) {
        const now = this.ctx.currentTime;
        nextDeck.gain.gain.cancelScheduledValues(now);
        nextDeck.gain.gain.setValueAtTime(targetGain, now);
      } else {
        nextDeck.el.volume = this.muted ? 0 : Math.min(1, this.volume * targetGain);
      }
    }

    // Reuse the already-buffered standby deck directly on a preload hit; otherwise reset cleanly.
    if (!standbyHit) {
      nextDeck.el.crossOrigin = corsSafe ? "anonymous" : null;
      nextDeck.el.src = url;
      nextDeck.el.load();
      this.callbacks.onBufferUpdate?.(0, true);
    } else {
      this.emitBuffer(nextIdx, nextDeck, false);
    }

    // Always begin from startAtSec (default 0) so quiet/ambient intros are never skipped.
    const seekSec = nextDeck.cueStartSec + Math.max(0, opts.startAtSec ?? 0);
    if (seekSec > 0) {
      const applySeek = () => {
        if (!this.isLiveDeck(nextIdx, nextDeck)) return;
        nextDeck.el.currentTime = seekSec;
      };
      if (nextDeck.el.readyState >= 1) applySeek();
      else nextDeck.el.addEventListener("loadedmetadata", applySeek, { once: true });
    }

    if (opts.autoplay !== false) {
      try {
        await nextDeck.el.play();
      } catch (err) {
        // Ignore superseded loads or AbortError from rapid track skipping.
        if (gen !== this.loadGen) return;
        if (err instanceof DOMException && err.name === "AbortError") return;
        this.callbacks.onPlayState(false);
        this.callbacks.onError(err instanceof Error ? err.message : "Unable to start playback");
      }
    }
  }

  async play() {
    this.ensureAudioGraph();
    if (this.ctx?.state === "suspended") {
      try {
        await this.ctx.resume();
      } catch {
        // Ignore
      }
    }
    const deck = this.decks[this.active]!;
    if (deck.el.src) {
      this.endedGuard = false;
      try {
        await deck.el.play();
      } catch (err) {
        if (err instanceof DOMException && err.name === "AbortError") return;
        throw err;
      }
    }
  }

  /** Reports whether the active audio deck has a loaded, non-errored source URL. */
  hasLoadedSource(): boolean {
    const deck = this.decks[this.active]!;
    return Boolean(deck.el.src) && !deck.el.error;
  }

  /** Restarts the active track from its beginning (used for Repeat One fallback and CUE tracks). */
  async replay(): Promise<boolean> {
    this.endedGuard = false;
    const idx = this.active;
    const deck = this.decks[idx]!;
    if (!this.isLiveDeck(idx, deck) || !deck.el.src) return false;
    deck.lastPosSec = 0;
    deck.el.currentTime = deck.cueStartSec;
    try {
      await this.play();
      return true;
    } catch {
      return false;
    }
  }

  /** Enables or disables native single-track looping on the active deck (when not a CUE slice). */
  setLoop(enabled: boolean) {
    this.loopEnabled = enabled;
    const deck = this.decks[this.active]!;
    deck.el.loop = enabled && deck.cueEndSec <= deck.cueStartSec;
  }

  pause() {
    this.decks[this.active]!.el.pause();
  }

  stop() {
    this.loadGen++;
    this.stopTick();
    for (const d of this.decks) {
      this.clearFadeTimer(d);
      d.gen = -1;
      d.lastPosSec = 0;
      d.el.pause();
      d.el.removeAttribute("src");
      d.el.load();
    }
    this.buffering = false;
    this.callbacks.onPlayState(false);
    this.callbacks.onTimeUpdate(0, 0);
    this.callbacks.onBufferUpdate?.(0, false);
  }

  seek(relSec: number) {
    const deck = this.decks[this.active]!;
    const abs = deck.cueStartSec + Math.max(0, relSec);
    if (Number.isFinite(abs)) {
      this.endedGuard = false;
      deck.lastPosSec = Math.max(0, relSec);
      deck.el.currentTime = abs;
    }
  }

  setVolume(vol: number) {
    this.volume = Math.max(0, Math.min(1, vol));
    if (this.masterGain && this.ctx) {
      this.masterGain.gain.setTargetAtTime(this.muted ? 0 : this.volume, this.ctx.currentTime, 0.02);
    } else {
      for (const d of this.decks) {
        const gain = this.targetGain(d.loudnessLufs);
        d.el.volume = this.muted ? 0 : Math.max(0, Math.min(1, this.volume * gain));
      }
    }
  }

  setMuted(muted: boolean) {
    this.muted = muted;
    this.setVolume(this.volume);
  }

  setLoudnessEnabled(enabled: boolean) {
    this.loudnessEnabled = enabled;
    const deck = this.decks[this.active]!;
    const gain = this.targetGain(deck.loudnessLufs);
    if (this.ctx && deck.gain) {
      deck.gain.gain.setTargetAtTime(gain, this.ctx.currentTime, 0.05);
    } else {
      deck.el.volume = this.muted ? 0 : Math.max(0, Math.min(1, this.volume * gain));
    }
  }

  setEqGains(gains: number[]) {
    this.eqGains = EQ_BANDS.map((_, i) => Math.max(-12, Math.min(12, gains[i] ?? 0)));
    if (this.ctx) {
      for (let i = 0; i < this.eqFilters.length; i++) {
        this.eqFilters[i]!.gain.setTargetAtTime(this.eqGains[i] ?? 0, this.ctx.currentTime, 0.03);
      }
    }
  }

  getFrequencyData(target: Uint8Array<ArrayBuffer>): boolean {
    if (!this.analyser) return false;
    this.analyser.getByteFrequencyData(target);
    return true;
  }

  /** Returns the live high-resolution playhead position in milliseconds, or null if idle. */
  getPositionMs(): number | null {
    const idx = this.active;
    const deck = this.decks[idx];
    if (!deck || !this.isLiveDeck(idx, deck)) return null;
    const el = deck.el;
    if (!Number.isFinite(el.currentTime)) return null;
    return Math.max(0, (el.currentTime - deck.cueStartSec) * 1000);
  }

  dispose() {
    this.stop();
    if (this.ctx) {
      void this.ctx.close();
      this.ctx = undefined;
    }
  }
}
