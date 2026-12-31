import { describe, expect, it } from "vitest";
import {
  computeJustifiedRows,
  formatPhotoBytes,
  formatPhotoDuration,
  formatPhotoMonth,
  thumbHashToRGBA,
} from "./photos.ts";

describe("photos client-ts utilities", () => {
  it("decodes compact ThumbHash bytes to valid RGBA pixels", () => {
    // Valid 25-byte ThumbHash sample from a landscape test photo.
    const sample = new Uint8Array([
      0x19, 0xf9, 0x05, 0x2d, 0x92, 0x04, 0xb6, 0x83, 0x67, 0x88, 0x77, 0x84,
      0x67, 0x18, 0x87, 0x8b, 0x0c, 0xb8, 0x74, 0x80, 0xb7,
    ]);
    const decoded = thumbHashToRGBA(sample);
    expect(decoded).not.toBeNull();
    expect(decoded!.w).toBeGreaterThan(0);
    expect(decoded!.h).toBeGreaterThan(0);
    expect(decoded!.rgba.length).toBe(decoded!.w * decoded!.h * 4);
    // Opaque alpha when hasAlpha is false.
    expect(decoded!.rgba[3]).toBe(255);
  });

  it("packs justified rows filling container width while preserving ratios", () => {
    const tiles = [
      { id: "a", aspectRatio: 1.5 },
      { id: "b", aspectRatio: 1.5 },
      { id: "c", aspectRatio: 0.75 },
      { id: "d", aspectRatio: 1.33 },
      { id: "e", aspectRatio: 1.5 },
    ];
    const rows = computeJustifiedRows(tiles, 800, 200, 4);
    expect(rows.length).toBeGreaterThanOrEqual(2);
    const totalPlaced = rows.reduce((sum, r) => sum + r.tiles.length, 0);
    expect(totalPlaced).toBe(tiles.length);
    // First row fills roughly 800px.
    const firstRowWidth =
      rows[0]!.tiles.reduce((s, t) => s + t.width, 0) + (rows[0]!.tiles.length - 1) * 4;
    expect(Math.abs(firstRowWidth - 800)).toBeLessThanOrEqual(6);
  });

  it("formats durations, months, and byte sizes cleanly", () => {
    expect(formatPhotoDuration(65_000)).toBe("1:05");
    expect(formatPhotoDuration(3_661_000)).toBe("1:01:01");
    expect(formatPhotoMonth(202606, "en-US")).toContain("2026");
    expect(formatPhotoBytes(1_536 * 1024 * 1024)).toBe("1.5 GB");
  });
});
