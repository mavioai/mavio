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
  autoplay?: boolean;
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
  loudnessLufs?: number;
}

export class MusicAudioEngine {
  private ctx?: AudioContext;
  private decks: [Deck, Deck];
  private active = 0;
  private eqFilters: BiquadFilterNode[] = [];
  private masterGain?: GainNode;
  private analyser?: AnalyserNode;
  private eqGains: number[] = [...EQ_PRESETS.flat.gains];
  private volume = 0.9;
  private muted = false;
  private loudnessEnabled = true;
  private callbacks: EngineCallbacks;
  private endedGuard = false;
  private buffering = false;
  private tickTimer?: number;

  constructor(callbacks: EngineCallbacks) {
    this.callbacks = callbacks;
    this.decks = [this.createDeck(0), this.createDeck(1)];
  }

  private emitBuffer(idx: number, deck: Deck, nextBuffering?: boolean) {
    if (this.active !== idx) return;
    if (nextBuffering !== undefined) this.buffering = nextBuffering;
    const el = deck.el;
    const cueStart = deck.cueStartSec;
    const cueEnd = deck.cueEndSec;
    const dur = cueEnd > cueStart ? cueEnd - cueStart : Number.isFinite(el.duration) && el.duration > 0 ? el.duration : 0;
    let ratio = 0;
    if (dur > 0 && el.buffered.length > 0) {
      const cur = el.currentTime;
      let bestEnd = 0;
      for (let i = 0; i < el.buffered.length; i++) {
        const s = el.buffered.start(i);
        const e = el.buffered.end(i);
        if (s <= cur + 0.5 && e > bestEnd) {
          bestEnd = e;
        }
      }
      if (bestEnd === 0) {
        bestEnd = el.buffered.end(el.buffered.length - 1);
      }
      ratio = Math.max(0, Math.min(1, (bestEnd - cueStart) / dur));
    }
    this.callbacks.onBufferUpdate?.(ratio, this.buffering);
  }

  private startTick() {
    if (this.tickTimer !== undefined || typeof window === "undefined") return;
    this.tickTimer = window.setInterval(() => {
      const deck = this.decks[this.active]!;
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
      const rawDur = cueEnd > cueStart ? cueEnd - cueStart : Number.isFinite(el.duration) ? el.duration : 0;
      this.callbacks.onTimeUpdate(relPos * 1000, rawDur * 1000);
    }, 100);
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
    const deck: Deck = { el, cueStartSec: 0, cueEndSec: 0 };

    el.addEventListener("timeupdate", () => {
      if (this.active !== idx) return;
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
      const rawDur = cueEnd > cueStart ? cueEnd - cueStart : Number.isFinite(el.duration) ? el.duration : 0;
      this.callbacks.onTimeUpdate(relPos * 1000, rawDur * 1000);
      this.emitBuffer(idx, deck, !el.paused && el.readyState >= 3 ? false : undefined);
    });

    el.addEventListener("progress", () => this.emitBuffer(idx, deck));
    el.addEventListener("loadedmetadata", () => this.emitBuffer(idx, deck));
    el.addEventListener("loadeddata", () => this.emitBuffer(idx, deck));
    el.addEventListener("seeked", () => {
      this.emitBuffer(idx, deck, el.readyState >= 3 ? false : undefined);
    });
    el.addEventListener("canplay", () => this.emitBuffer(idx, deck, false));
    el.addEventListener("canplaythrough", () => this.emitBuffer(idx, deck, false));
    el.addEventListener("waiting", () => this.emitBuffer(idx, deck, true));
    el.addEventListener("stalled", () => {
      if (!el.paused && el.readyState < 3) this.emitBuffer(idx, deck, true);
    });

    el.addEventListener("playing", () => {
      if (this.active === idx) {
        this.emitBuffer(idx, deck, false);
        this.callbacks.onPlayState(true);
        this.startTick();
      }
    });
    el.addEventListener("play", () => {
      if (this.active === idx) {
        this.callbacks.onPlayState(true);
        this.startTick();
      }
    });
    el.addEventListener("pause", () => {
      if (this.active === idx) {
        this.emitBuffer(idx, deck, false);
        this.callbacks.onPlayState(false);
        this.stopTick();
      }
    });
    el.addEventListener("ended", () => {
      if (this.active === idx && !this.endedGuard) {
        this.endedGuard = true;
        this.stopTick();
        this.callbacks.onEnded();
      }
    });
    el.addEventListener("error", () => {
      if (this.active === idx) {
        this.emitBuffer(idx, deck, false);
        this.stopTick();
        this.callbacks.onError(el.error?.message || "Audio playback failed");
      }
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

  async loadTrack(url: string, opts: LoadTrackOptions = {}) {
    this.ensureAudioGraph();
    if (this.ctx?.state === "suspended") {
      try {
        await this.ctx.resume();
      } catch {
        // Ignore autoplay resume errors; user gesture will resume.
      }
    }

    const crossfade = Math.max(0, Math.min(12, opts.crossfadeSec ?? 0));
    const prevIdx = this.active;
    const prevDeck = this.decks[prevIdx]!;
    const useSwap = crossfade > 0.1 && !prevDeck.el.paused && prevDeck.el.src !== "";
    const nextIdx = useSwap ? (prevIdx === 0 ? 1 : 0) : prevIdx;
    const nextDeck = this.decks[nextIdx]!;

    this.active = nextIdx;
    this.endedGuard = false;
    this.buffering = true;
    this.callbacks.onBufferUpdate?.(0, true);
    nextDeck.cueStartSec = Math.max(0, opts.cueStartSec ?? 0);
    nextDeck.cueEndSec = Math.max(0, opts.cueEndSec ?? 0);
    nextDeck.loudnessLufs = opts.loudnessLufs;

    const targetGain = this.targetGain(opts.loudnessLufs);

    if (useSwap && this.ctx && prevDeck.gain && nextDeck.gain) {
      const now = this.ctx.currentTime;
      prevDeck.gain.gain.cancelScheduledValues(now);
      prevDeck.gain.gain.setValueAtTime(prevDeck.gain.gain.value, now);
      prevDeck.gain.gain.linearRampToValueAtTime(0, now + crossfade);
      setTimeout(() => {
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
      if (prevIdx !== nextIdx) {
        prevDeck.el.pause();
      }
      if (this.ctx && nextDeck.gain) {
        const now = this.ctx.currentTime;
        nextDeck.gain.gain.cancelScheduledValues(now);
        nextDeck.gain.gain.setValueAtTime(targetGain, now);
      } else {
        nextDeck.el.volume = this.muted ? 0 : Math.min(1, this.volume * targetGain);
      }
    }

    nextDeck.el.src = url;
    const seekSec = nextDeck.cueStartSec + Math.max(0, opts.startAtSec ?? 0);
    if (seekSec > 0) {
      const applySeek = () => {
        nextDeck.el.currentTime = seekSec;
      };
      if (nextDeck.el.readyState >= 1) applySeek();
      else nextDeck.el.addEventListener("loadedmetadata", applySeek, { once: true });
    }

    if (opts.autoplay !== false) {
      try {
        await nextDeck.el.play();
      } catch (err) {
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
      await deck.el.play();
    }
  }

  pause() {
    this.decks[this.active]!.el.pause();
  }

  stop() {
    this.stopTick();
    for (const d of this.decks) {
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
      deck.el.currentTime = abs;
    }
  }

  setVolume(vol: number) {
    this.volume = Math.max(0, Math.min(1, vol));
    if (this.masterGain && this.ctx) {
      this.masterGain.gain.setTargetAtTime(this.muted ? 0 : this.volume, this.ctx.currentTime, 0.02);
    } else {
      this.decks[this.active]!.el.volume = this.muted ? 0 : this.volume;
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

  dispose() {
    this.stop();
    if (this.ctx) {
      void this.ctx.close();
      this.ctx = undefined;
    }
  }
}
