import { describe, expect, it } from "vitest";

import { decodeWaveformPeaks, formatTrackTime, loudnessGainLinear } from "./music.ts";

describe("music helpers", () => {
  it("computes clamped EBU R128 loudness gain", () => {
    expect(loudnessGainLinear(undefined)).toBe(1);
    expect(loudnessGainLinear(0)).toBe(1);
    expect(loudnessGainLinear(-14, -14)).toBeCloseTo(1, 5);
    // Louder track (-8 LUFS) gets attenuated by 6 dB (~0.501x)
    expect(loudnessGainLinear(-8, -14)).toBeCloseTo(Math.pow(10, -6 / 20), 4);
    // Extreme values clamp to ±12 dB
    expect(loudnessGainLinear(-50, -14)).toBeCloseTo(Math.pow(10, 12 / 20), 4);
    expect(loudnessGainLinear(10, -14)).toBeCloseTo(Math.pow(10, -12 / 20), 4);
  });

  it("decodes waveform peak bytes with non-zero floor", () => {
    expect(decodeWaveformPeaks(undefined)).toEqual([]);
    const peaks = decodeWaveformPeaks(new Uint8Array([0, 128, 255]));
    expect(peaks).toHaveLength(3);
    expect(peaks[0]).toBeCloseTo(0.04, 4);
    expect(peaks[1]).toBeCloseTo(128 / 255, 4);
    expect(peaks[2]).toBeCloseTo(1, 4);
  });

  it("formats track times cleanly", () => {
    expect(formatTrackTime(0)).toBe("0:00");
    expect(formatTrackTime(-500)).toBe("0:00");
    expect(formatTrackTime(65_000)).toBe("1:05");
    expect(formatTrackTime(3_661_000)).toBe("1:01:01");
  });
});
