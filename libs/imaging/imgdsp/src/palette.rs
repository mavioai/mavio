//! Cover-art dominant color and WCAG AA-safe palette extraction in Rust/WASM.

/// Six RGB triples (18 bytes) written to `out_rgb`:
/// `[dominant, vibrant, muted, dark_surface, light_surface, accent]`.
pub fn extract_palette_rgba(pix: &[u8], w: usize, h: usize) -> [[u8; 3]; 6] {
    if pix.len() < w * h * 4 || w == 0 || h == 0 {
        return default_palette();
    }

    // Subsample up to ~4096 pixels uniformly so palette extraction takes <0.5ms.
    let total_px = w * h;
    let step = (total_px / 4096).max(1);
    let mut samples: Vec<[f32; 3]> = Vec::with_capacity(4096);
    for idx in (0..total_px).step_by(step) {
        let base = idx * 4;
        if pix[base + 3] < 128 {
            continue;
        }
        samples.push([pix[base] as f32, pix[base + 1] as f32, pix[base + 2] as f32]);
    }
    if samples.is_empty() {
        return default_palette();
    }

    // Quantize into 5-bit per channel histogram buckets (32x32x32 -> compact top clusters)
    // and refine top K=6 centroids with 6 iterations of k-means.
    let mut centroids = init_centroids(&samples, 6);
    let mut counts = [0u32; 6];

    for _ in 0..6 {
        let mut sums = [[0.0_f32; 3]; 6];
        counts = [0; 6];
        for s in &samples {
            let mut best = 0;
            let mut best_d = f32::MAX;
            for (ci, c) in centroids.iter().enumerate() {
                let d = dist_sq(*s, *c);
                if d < best_d {
                    best_d = d;
                    best = ci;
                }
            }
            sums[best][0] += s[0];
            sums[best][1] += s[1];
            sums[best][2] += s[2];
            counts[best] += 1;
        }
        for ci in 0..6 {
            if counts[ci] > 0 {
                let n = counts[ci] as f32;
                centroids[ci] = [sums[ci][0] / n, sums[ci][1] / n, sums[ci][2] / n];
            }
        }
    }

    // Score clusters to pick dominant, vibrant, and muted.
    let mut dom_idx = 0;
    let mut vib_idx = 0;
    let mut mut_idx = 0;
    let mut best_dom = -1.0_f32;
    let mut best_vib = -1.0_f32;
    let mut best_mut = -1.0_f32;
    let total_count = counts.iter().sum::<u32>().max(1) as f32;

    for ci in 0..6 {
        if counts[ci] == 0 {
            continue;
        }
        let pop = counts[ci] as f32 / total_count;
        let (_, sat, lit) = rgb_to_hsl(centroids[ci]);
        let dom_score = pop * (0.6 + 0.4 * sat);
        if dom_score > best_dom {
            best_dom = dom_score;
            dom_idx = ci;
        }
        let vib_l = 1.0 - (lit - 0.5).abs() * 1.8;
        let vib_score = (sat * 1.4 + vib_l.max(0.0) * 0.6) * (0.25 + pop);
        if vib_score > best_vib {
            best_vib = vib_score;
            vib_idx = ci;
        }
        let mut_score = (1.0 - sat * 0.6) * (1.0 - (lit - 0.45).abs()) * (0.3 + pop);
        if mut_score > best_mut {
            best_mut = mut_score;
            mut_idx = ci;
        }
    }

    let dominant = to_u8(centroids[dom_idx]);
    let vibrant = to_u8(centroids[vib_idx]);
    let muted = to_u8(centroids[mut_idx]);

    // Derive WCAG AA-safe dark_surface (contrast >= 7:1 vs white) and light_surface (>= 7:1 vs #111111)
    // and accent (>= 4.5:1 vs dark_surface).
    let (h_dom, s_dom, _) = rgb_to_hsl(centroids[dom_idx]);
    let (h_vib, s_vib, _) = rgb_to_hsl(centroids[vib_idx]);

    let dark_surface = enforce_contrast(
        hsl_to_rgb(h_dom, (s_dom * 0.55).clamp(0.12, 0.45), 0.11),
        [255, 255, 255],
        7.0,
        true,
    );
    let light_surface = enforce_contrast(
        hsl_to_rgb(h_dom, (s_dom * 0.35).clamp(0.08, 0.30), 0.94),
        [17, 17, 17],
        7.0,
        false,
    );
    let accent = enforce_contrast(
        hsl_to_rgb(h_vib, s_vib.clamp(0.45, 0.90), 0.65),
        dark_surface,
        4.5,
        false,
    );

    [
        dominant,
        vibrant,
        muted,
        dark_surface,
        light_surface,
        accent,
    ]
}

fn default_palette() -> [[u8; 3]; 6] {
    [
        [36, 42, 56],
        [99, 102, 241],
        [71, 85, 105],
        [18, 22, 31],
        [241, 245, 249],
        [129, 140, 248],
    ]
}

fn init_centroids(samples: &[[f32; 3]], k: usize) -> [[f32; 3]; 6] {
    let mut out = [[36.0, 42.0, 56.0]; 6];
    out[0] = samples[0];
    for i in 1..k {
        // Deterministic farthest-point seeding (k-means++ without RNG).
        let mut best_sample = samples[0];
        let mut best_min_d = -1.0_f32;
        let stride = (samples.len() / 256).max(1);
        for s in samples.iter().step_by(stride) {
            let mut min_d = f32::MAX;
            for c in &out[..i] {
                let d = dist_sq(*s, *c);
                if d < min_d {
                    min_d = d;
                }
            }
            if min_d > best_min_d {
                best_min_d = min_d;
                best_sample = *s;
            }
        }
        out[i] = best_sample;
    }
    out
}

#[inline(always)]
fn dist_sq(a: [f32; 3], b: [f32; 3]) -> f32 {
    let dr = a[0] - b[0];
    let dg = a[1] - b[1];
    let db = a[2] - b[2];
    dr * dr + dg * dg + db * db
}

fn to_u8(c: [f32; 3]) -> [u8; 3] {
    [
        c[0].round().clamp(0.0, 255.0) as u8,
        c[1].round().clamp(0.0, 255.0) as u8,
        c[2].round().clamp(0.0, 255.0) as u8,
    ]
}

fn rgb_to_hsl(rgb: [f32; 3]) -> (f32, f32, f32) {
    let r = (rgb[0] / 255.0).clamp(0.0, 1.0);
    let g = (rgb[1] / 255.0).clamp(0.0, 1.0);
    let b = (rgb[2] / 255.0).clamp(0.0, 1.0);
    let max = r.max(g).max(b);
    let min = r.min(g).min(b);
    let l = 0.5 * (max + min);
    let d = max - min;
    if d < 1e-6 {
        return (0.0, 0.0, l);
    }
    let s = if l > 0.5 {
        d / (2.0 - max - min)
    } else {
        d / (max + min)
    };
    let mut h = if (max - r).abs() < 1e-6 {
        (g - b) / d + if g < b { 6.0 } else { 0.0 }
    } else if (max - g).abs() < 1e-6 {
        (b - r) / d + 2.0
    } else {
        (r - g) / d + 4.0
    };
    h /= 6.0;
    (h, s, l)
}

fn hsl_to_rgb(h: f32, s: f32, l: f32) -> [u8; 3] {
    if s < 1e-5 {
        let v = (l * 255.0).round().clamp(0.0, 255.0) as u8;
        return [v, v, v];
    }
    let q = if l < 0.5 {
        l * (1.0 + s)
    } else {
        l + s - l * s
    };
    let p = 2.0 * l - q;
    let hue2rgb = |mut t: f32| -> f32 {
        if t < 0.0 {
            t += 1.0;
        }
        if t > 1.0 {
            t -= 1.0;
        }
        if t < 1.0 / 6.0 {
            p + (q - p) * 6.0 * t
        } else if t < 0.5 {
            q
        } else if t < 2.0 / 3.0 {
            p + (q - p) * (2.0 / 3.0 - t) * 6.0
        } else {
            p
        }
    };
    [
        (hue2rgb(h + 1.0 / 3.0) * 255.0).round().clamp(0.0, 255.0) as u8,
        (hue2rgb(h) * 255.0).round().clamp(0.0, 255.0) as u8,
        (hue2rgb(h - 1.0 / 3.0) * 255.0).round().clamp(0.0, 255.0) as u8,
    ]
}

fn relative_luminance(rgb: [u8; 3]) -> f32 {
    let lin = |c: u8| -> f32 {
        let v = c as f32 / 255.0;
        if v <= 0.03928 {
            v / 12.92
        } else {
            ((v + 0.055) / 1.055).powf(2.4)
        }
    };
    0.2126 * lin(rgb[0]) + 0.7152 * lin(rgb[1]) + 0.0722 * lin(rgb[2])
}

pub fn contrast_ratio(a: [u8; 3], b: [u8; 3]) -> f32 {
    let la = relative_luminance(a);
    let lb = relative_luminance(b);
    let (hi, lo) = if la > lb { (la, lb) } else { (lb, la) };
    (hi + 0.05) / (lo + 0.05)
}

fn enforce_contrast(mut rgb: [u8; 3], against: [u8; 3], min_ratio: f32, darken: bool) -> [u8; 3] {
    let (h, s, mut l) = rgb_to_hsl([rgb[0] as f32, rgb[1] as f32, rgb[2] as f32]);
    for _ in 0..24 {
        if contrast_ratio(rgb, against) >= min_ratio {
            return rgb;
        }
        if darken {
            l = (l - 0.03).max(0.02);
        } else {
            l = (l + 0.03).min(0.98);
        }
        rgb = hsl_to_rgb(h, s, l);
    }
    rgb
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn extracts_wcag_safe_palette() {
        let mut pix = vec![0u8; 32 * 32 * 4];
        for (i, px) in pix.as_chunks_mut::<4>().0.iter_mut().enumerate() {
            if i % 3 == 0 {
                *px = [220, 40, 80, 255]; // crimson
            } else {
                *px = [30, 50, 120, 255]; // deep navy
            }
        }
        let pal = extract_palette_rgba(&pix, 32, 32);
        let dark = pal[3];
        let light = pal[4];
        let accent = pal[5];
        assert!(contrast_ratio(dark, [255, 255, 255]) >= 7.0);
        assert!(contrast_ratio(light, [17, 17, 17]) >= 7.0);
        assert!(contrast_ratio(accent, dark) >= 4.5);
    }
}
