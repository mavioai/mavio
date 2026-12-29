//! In-core streaming SIMD-friendly audio analysis for Mavio Music:
//! - EBU R128 integrated loudness (ITU-R BS.1770-4 K-weighting + dual gating) & true peak
//! - Fade-in / fade-out loudness edge timestamps for smart crossfade
//! - Spectral-flux onset envelope & autocorrelation BPM estimation
//! - 12-bin chromagram & Krumhansl-Schmuckler musical key detection
//! - Energy, danceability, valence & acousticness descriptors (0..1)
//! - 128-point normalized waveform peaks for seek-bar visualization
//! - Compact 64x32-bit chroma acoustic subfingerprint
//!
//! All stages execute incrementally over fixed-size streaming PCM chunks so
//! single-worker peak memory stays within a few megabytes even for long 48 kHz
//! stereo tracks.

use realfft::{RealFftPlanner, RealToComplex, num_complex::Complex};
use std::f64::consts::PI;
use std::sync::Arc;

pub const WAVEFORM_BINS: usize = 128;
pub const FINGERPRINT_LEN: usize = 64;
const FFT_SIZE: usize = 1024;
const HOP_SIZE: usize = 512;

/// C-compatible fixed-layout analysis result written directly to WASM memory.
#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct AudioAnalysisOutput {
    pub loudness_lufs: f64,
    pub true_peak_dbtp: f64,
    pub fade_in_ms: i64,
    pub fade_out_ms: i64,
    pub bpm: f64,
    pub bpm_confidence: f64,
    pub energy: f64,
    pub danceability: f64,
    pub valence: f64,
    pub acousticness: f64,
    pub key_index: i32, // 0=C, 1=C#, ..., 11=B, -1=unknown
    pub is_major: i32,  // 1=major, 0=minor
    pub key_confidence: f64,
    pub duration_ms: i64,
    pub fingerprint_count: u32,
    pub _pad: u32,
    pub waveform_peaks: [u8; WAVEFORM_BINS],
    pub fingerprint: [u32; FINGERPRINT_LEN],
}

impl Default for AudioAnalysisOutput {
    fn default() -> Self {
        Self {
            loudness_lufs: -23.0,
            true_peak_dbtp: -1.0,
            fade_in_ms: 0,
            fade_out_ms: 0,
            bpm: 0.0,
            bpm_confidence: 0.0,
            energy: 0.0,
            danceability: 0.0,
            valence: 0.5,
            acousticness: 0.5,
            key_index: -1,
            is_major: 1,
            key_confidence: 0.0,
            duration_ms: 0,
            fingerprint_count: 0,
            _pad: 0,
            waveform_peaks: [0; WAVEFORM_BINS],
            fingerprint: [0; FINGERPRINT_LEN],
        }
    }
}

/// Direct Form II Transposed biquad filter.
#[derive(Clone, Copy)]
struct Biquad {
    b0: f64,
    b1: f64,
    b2: f64,
    a1: f64,
    a2: f64,
    z1: f64,
    z2: f64,
}

impl Biquad {
    fn new(b0: f64, b1: f64, b2: f64, a1: f64, a2: f64) -> Self {
        Self {
            b0,
            b1,
            b2,
            a1,
            a2,
            z1: 0.0,
            z2: 0.0,
        }
    }

    #[inline(always)]
    fn process(&mut self, x: f64) -> f64 {
        let y = self.b0 * x + self.z1;
        self.z1 = self.b1 * x - self.a1 * y + self.z2;
        self.z2 = self.b2 * x - self.a2 * y;
        y
    }
}

/// ITU-R BS.1770-4 Stage 1 (head-related high shelf +4dB @ ~1681Hz) and
/// Stage 2 (RLB high-pass @ ~38Hz) computed via bilinear transform for any sample rate.
fn k_weighting_filters(sample_rate: f64) -> (Biquad, Biquad) {
    let db = 3.999843853973347_f64;
    let f0 = 1681.974450955533_f64;
    let q = 0.7071752369554196_f64;
    let k = (PI * f0 / sample_rate).tan();
    let vh = 10.0_f64.powf(db / 20.0);
    let vb = vh.powf(0.4996667741545416);
    let a0 = 1.0 + k / q + k * k;
    let s1 = Biquad::new(
        (vh + vb * k / q + k * k) / a0,
        2.0 * (k * k - vh) / a0,
        (vh - vb * k / q + k * k) / a0,
        2.0 * (k * k - 1.0) / a0,
        (1.0 - k / q + k * k) / a0,
    );

    let f0_hp = 38.13547087602444_f64;
    let q_hp = 0.5003270373238773_f64;
    let k_hp = (PI * f0_hp / sample_rate).tan();
    let a0_hp = 1.0 + k_hp / q_hp + k_hp * k_hp;
    let s2 = Biquad::new(
        1.0 / a0_hp,
        -2.0 / a0_hp,
        1.0 / a0_hp,
        2.0 * (k_hp * k_hp - 1.0) / a0_hp,
        (1.0 - k_hp / q_hp + k_hp * k_hp) / a0_hp,
    );

    (s1, s2)
}

// Krumhansl-Schmuckler tonal hierarchy profiles (normalized to zero-mean).
const MAJOR_PROFILE: [f64; 12] = [
    6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88,
];
const MINOR_PROFILE: [f64; 12] = [
    6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17,
];

// ITU-R BS.1770-4 Annex 2 4x oversampling polyphase FIR filter (4 phases x 12 taps).
const TP_TAPS: usize = 12;
const TP_PHASES: [[f64; TP_TAPS]; 4] = [
    [
        0.0017089843750,
        -0.0291748046875,
        -0.0189208984375,
        -0.0083007812500,
        0.0209960937500,
        0.9999999999999,
        0.0209960937500,
        -0.0083007812500,
        -0.0189208984375,
        -0.0291748046875,
        0.0017089843750,
        0.0,
    ],
    [
        -0.0291748046875,
        0.0292968750000,
        0.0517578125000,
        -0.0976562500000,
        0.3125000000000,
        0.8535156250000,
        -0.1757812500000,
        0.0664062500000,
        -0.0175781250000,
        -0.0078125000000,
        0.0146484375000,
        -0.0009765625000,
    ],
    [
        -0.0189208984375,
        0.0517578125000,
        -0.0312500000000,
        -0.1171875000000,
        0.6132812500000,
        0.6132812500000,
        -0.1171875000000,
        -0.0312500000000,
        0.0517578125000,
        -0.0189208984375,
        0.0,
        0.0,
    ],
    [
        -0.0009765625000,
        0.0146484375000,
        -0.0078125000000,
        -0.0175781250000,
        0.0664062500000,
        -0.1757812500000,
        0.8535156250000,
        0.3125000000000,
        -0.0976562500000,
        0.0517578125000,
        0.0292968750000,
        -0.0291748046875,
    ],
];

/// Stateful streaming audio analyzer consuming interleaved f32 PCM in chunks.
pub struct StreamingAnalyzer {
    channels: usize,
    sr: f64,
    total_frames: usize,

    // BS.1770-4 K-weighting & 4x polyphase FIR true peak
    f1: Vec<Biquad>,
    f2: Vec<Biquad>,
    tp_hist: Vec<[f64; TP_TAPS]>,
    tp_pos: usize,
    max_peak: f64,
    rms_sum: f64,

    // 100ms hop accumulators (O(duration_sec * 10) scalars)
    hop_100ms: usize,
    cur_hop_energy: f64,
    cur_hop_count: usize,
    cur_hop_peak: f32,
    hop_energy: Vec<f64>,
    hop_counts: Vec<usize>,
    hop_peaks: Vec<f32>,

    // Incremental STFT state (bounded to FFT_SIZE = 1024 samples)
    r2c: Arc<dyn RealToComplex<f32>>,
    window: Vec<f32>,
    bin_chroma: Vec<Option<usize>>,
    stft_buf: Vec<f32>,
    stft_input: Vec<f32>,
    stft_spectrum: Vec<Complex<f32>>,
    stft_scratch: Vec<Complex<f32>>,
    prev_mag: Vec<f32>,
    stft_frame_idx: usize,
    flux: Vec<f64>,
    global_chroma: [f64; 12],
    chroma_frames: Vec<[f64; 12]>,
    centroid_sum: f64,
    flatness_sum: f64,
    high_band_ratio_sum: f64,
    valid_frames: usize,
}

impl StreamingAnalyzer {
    pub fn new(channels: usize, sample_rate: u32) -> Option<Self> {
        if channels == 0 || sample_rate < 8000 {
            return None;
        }
        let sr = sample_rate as f64;
        let (s1_proto, s2_proto) = k_weighting_filters(sr);
        let hop_100ms = ((sr * 0.1).round() as usize).max(1);

        let mut planner = RealFftPlanner::<f32>::new();
        let r2c = planner.plan_fft_forward(FFT_SIZE);
        let stft_input = r2c.make_input_vec();
        let stft_spectrum = r2c.make_output_vec();
        let stft_scratch = r2c.make_scratch_vec();

        let window: Vec<f32> = (0..FFT_SIZE)
            .map(|i| 0.5 * (1.0 - (2.0 * std::f32::consts::PI * i as f32 / FFT_SIZE as f32).cos()))
            .collect();

        let num_bins = FFT_SIZE / 2 + 1;
        let freq_per_bin = sr / FFT_SIZE as f64;
        let mut bin_chroma: Vec<Option<usize>> = vec![None; num_bins];
        for (b, slot) in bin_chroma.iter_mut().enumerate().skip(1) {
            let freq = b as f64 * freq_per_bin;
            if (65.0..=4200.0).contains(&freq) {
                let midi = 69.0 + 12.0 * (freq / 440.0).log2();
                let pc = (midi.round() as i32).rem_euclid(12) as usize;
                *slot = Some(pc);
            }
        }

        Some(Self {
            channels,
            sr,
            total_frames: 0,
            f1: vec![s1_proto; channels],
            f2: vec![s2_proto; channels],
            tp_hist: vec![[0.0_f64; TP_TAPS]; channels],
            tp_pos: 0,
            max_peak: 0.0,
            rms_sum: 0.0,
            hop_100ms,
            cur_hop_energy: 0.0,
            cur_hop_count: 0,
            cur_hop_peak: 0.0,
            hop_energy: Vec::new(),
            hop_counts: Vec::new(),
            hop_peaks: Vec::new(),
            r2c,
            window,
            bin_chroma,
            stft_buf: Vec::with_capacity(FFT_SIZE * 2),
            stft_input,
            stft_spectrum,
            stft_scratch,
            prev_mag: vec![0.0_f32; num_bins],
            stft_frame_idx: 0,
            flux: Vec::new(),
            global_chroma: [0.0_f64; 12],
            chroma_frames: Vec::new(),
            centroid_sum: 0.0,
            flatness_sum: 0.0,
            high_band_ratio_sum: 0.0,
            valid_frames: 0,
        })
    }

    /// Feeds interleaved f32 PCM samples into the analyzer.
    pub fn push(&mut self, samples: &[f32]) {
        let num_frames = samples.len() / self.channels;
        if num_frames == 0 {
            return;
        }
        let channels = self.channels;
        for frame in 0..num_frames {
            let base = frame * channels;
            let mut mono_val = 0.0_f64;
            let mut frame_kw_sq = 0.0_f64;
            let mut frame_abs_max = 0.0_f32;

            for ch in 0..channels {
                let s = samples[base + ch] as f64;
                let abs_s = s.abs();
                if abs_s > self.max_peak {
                    self.max_peak = abs_s;
                }
                let hist = &mut self.tp_hist[ch];
                hist[self.tp_pos] = s;
                for phase in &TP_PHASES[1..] {
                    let mut acc = 0.0_f64;
                    let mut idx = self.tp_pos;
                    for &coeff in phase {
                        acc += hist[idx] * coeff;
                        idx = if idx == 0 { TP_TAPS - 1 } else { idx - 1 };
                    }
                    let pa = acc.abs();
                    if pa > self.max_peak {
                        self.max_peak = pa;
                    }
                }
                let abs_f = abs_s as f32;
                if abs_f > frame_abs_max {
                    frame_abs_max = abs_f;
                }
                mono_val += s;

                let g = if channels >= 6 && ch == 3 {
                    0.0
                } else if channels >= 5 && ch >= 4 {
                    1.41
                } else {
                    1.0
                };
                let kw = self.f2[ch].process(self.f1[ch].process(s));
                frame_kw_sq += g * kw * kw;
            }
            self.tp_pos = (self.tp_pos + 1) % TP_TAPS;
            mono_val /= channels as f64;
            self.rms_sum += mono_val * mono_val;

            self.cur_hop_energy += frame_kw_sq;
            self.cur_hop_count += 1;
            if frame_abs_max > self.cur_hop_peak {
                self.cur_hop_peak = frame_abs_max;
            }
            if self.cur_hop_count >= self.hop_100ms {
                self.hop_energy.push(self.cur_hop_energy);
                self.hop_counts.push(self.cur_hop_count);
                self.hop_peaks.push(self.cur_hop_peak);
                self.cur_hop_energy = 0.0;
                self.cur_hop_count = 0;
                self.cur_hop_peak = 0.0;
            }

            self.stft_buf.push(mono_val as f32);
            if self.stft_buf.len() >= FFT_SIZE {
                self.process_stft_frame();
                self.stft_buf.drain(..HOP_SIZE);
            }
        }
        self.total_frames += num_frames;
    }

    fn process_stft_frame(&mut self) {
        for i in 0..FFT_SIZE {
            self.stft_input[i] = self.stft_buf[i] * self.window[i];
        }
        if self
            .r2c
            .process_with_scratch(
                &mut self.stft_input,
                &mut self.stft_spectrum,
                &mut self.stft_scratch,
            )
            .is_err()
        {
            self.stft_frame_idx += 1;
            return;
        }

        let num_bins = FFT_SIZE / 2 + 1;
        let freq_per_bin = self.sr / FFT_SIZE as f64;
        let mut frame_flux = 0.0_f32;
        let mut mag_sum = 0.0_f64;
        let mut weighted_freq = 0.0_f64;
        let mut log_mag_sum = 0.0_f64;
        let mut low_energy = 0.0_f64;
        let mut high_energy = 0.0_f64;
        let mut frame_chroma = [0.0_f64; 12];

        for b in 1..num_bins {
            let c = self.stft_spectrum[b];
            let mag = (c.re * c.re + c.im * c.im).sqrt();
            let diff = mag - self.prev_mag[b];
            if diff > 0.0 {
                frame_flux += diff;
            }
            self.prev_mag[b] = mag;

            let m64 = mag as f64;
            let freq = b as f64 * freq_per_bin;
            mag_sum += m64;
            weighted_freq += m64 * freq;
            log_mag_sum += (m64 + 1e-9).ln();
            if freq < 2000.0 {
                low_energy += m64 * m64;
            } else {
                high_energy += m64 * m64;
            }
            if let Some(pc) = self.bin_chroma[b] {
                frame_chroma[pc] += m64 * m64;
                self.global_chroma[pc] += m64 * m64;
            }
        }

        self.flux.push(frame_flux as f64);
        if self.stft_frame_idx.is_multiple_of(4) {
            self.chroma_frames.push(frame_chroma);
        }

        if mag_sum > 1e-6 {
            self.centroid_sum += (weighted_freq / mag_sum) / (self.sr * 0.5);
            let geo = (log_mag_sum / (num_bins - 1) as f64).exp();
            let arith = mag_sum / (num_bins - 1) as f64;
            self.flatness_sum += (geo / (arith + 1e-9)).clamp(0.0, 1.0);
            self.high_band_ratio_sum += high_energy / (low_energy + high_energy + 1e-12);
            self.valid_frames += 1;
        }
        self.stft_frame_idx += 1;
    }

    /// Finalizes all metrics and releases streaming buffers.
    pub fn finish(mut self) -> AudioAnalysisOutput {
        let mut out = AudioAnalysisOutput::default();
        if self.total_frames == 0 {
            return out;
        }
        if self.cur_hop_count > 0 {
            self.hop_energy.push(self.cur_hop_energy);
            self.hop_counts.push(self.cur_hop_count);
            self.hop_peaks.push(self.cur_hop_peak);
            self.cur_hop_count = 0;
        }

        out.duration_ms = ((self.total_frames as f64 / self.sr) * 1000.0).round() as i64;

        // Resample 100ms peaks into 128 normalized waveform bins.
        let mut bin_peaks = [0.0_f32; WAVEFORM_BINS];
        let nh = self.hop_peaks.len();
        if nh > 0 {
            if nh >= WAVEFORM_BINS {
                for (i, &pk) in self.hop_peaks.iter().enumerate() {
                    let b = (i * WAVEFORM_BINS / nh).min(WAVEFORM_BINS - 1);
                    if pk > bin_peaks[b] {
                        bin_peaks[b] = pk;
                    }
                }
            } else {
                for (b, slot) in bin_peaks.iter_mut().enumerate() {
                    let idx = (b * nh / WAVEFORM_BINS).min(nh - 1);
                    *slot = self.hop_peaks[idx];
                }
            }
        }
        let wf_max = bin_peaks.iter().copied().fold(0.0_f32, f32::max).max(1e-6);
        for (i, &p) in bin_peaks.iter().enumerate() {
            out.waveform_peaks[i] = ((p / wf_max).clamp(0.0, 1.0) * 255.0).round() as u8;
        }

        out.true_peak_dbtp = if self.max_peak > 1e-10 {
            20.0 * self.max_peak.log10()
        } else {
            -100.0
        };

        // EBU R128 400ms gated blocks (4 consecutive 100ms hops).
        let num_hops = self.hop_energy.len();
        let mut block_powers = Vec::new();
        let mut hop_lufs = Vec::with_capacity(num_hops);
        for i in 0..num_hops {
            let p = if self.hop_counts[i] > 0 {
                self.hop_energy[i] / self.hop_counts[i] as f64
            } else {
                0.0
            };
            let lufs = if p > 1e-12 {
                -0.691 + 10.0 * p.log10()
            } else {
                -120.0
            };
            hop_lufs.push(lufs);

            if i + 4 <= num_hops {
                let mut sum_e = 0.0;
                let mut sum_c = 0usize;
                for j in i..i + 4 {
                    sum_e += self.hop_energy[j];
                    sum_c += self.hop_counts[j];
                }
                if sum_c > 0 {
                    let bp = sum_e / sum_c as f64;
                    if bp > 1e-12 {
                        let blufs = -0.691 + 10.0 * bp.log10();
                        if blufs > -70.0 {
                            block_powers.push(bp);
                        }
                    }
                }
            }
        }

        if !block_powers.is_empty() {
            let mean_abs = block_powers.iter().sum::<f64>() / block_powers.len() as f64;
            let rel_thresh_lufs = -0.691 + 10.0 * mean_abs.log10() - 10.0;
            let rel_thresh_power = 10.0_f64.powf((rel_thresh_lufs + 0.691) / 10.0);
            let mut gated_sum = 0.0;
            let mut gated_cnt = 0usize;
            for &bp in &block_powers {
                if bp >= rel_thresh_power {
                    gated_sum += bp;
                    gated_cnt += 1;
                }
            }
            let final_power = if gated_cnt > 0 {
                gated_sum / gated_cnt as f64
            } else {
                mean_abs
            };
            out.loudness_lufs = (-0.691 + 10.0 * final_power.log10()).clamp(-70.0, 0.0);
        } else if self.rms_sum > 0.0 {
            let p = self.rms_sum / self.total_frames as f64;
            out.loudness_lufs = (-0.691 + 10.0 * p.log10()).clamp(-70.0, 0.0);
        }

        // Fade-in and fade-out loudness edges for smart crossfade.
        let edge_thresh = (out.loudness_lufs - 18.0).max(-48.0);
        let mut fade_in_hop = 0usize;
        for (i, &l) in hop_lufs.iter().enumerate() {
            if l >= edge_thresh {
                fade_in_hop = i;
                break;
            }
        }
        let mut fade_out_hop = num_hops.saturating_sub(1);
        for (i, &l) in hop_lufs.iter().enumerate().rev() {
            if l >= edge_thresh {
                fade_out_hop = i + 1;
                break;
            }
        }
        out.fade_in_ms = (fade_in_hop as i64 * 100).min(out.duration_ms);
        out.fade_out_ms = (fade_out_hop as i64 * 100).min(out.duration_ms);
        if out.fade_out_ms <= out.fade_in_ms {
            out.fade_in_ms = 0;
            out.fade_out_ms = out.duration_ms;
        }

        // BPM, key, spectral descriptors & chroma subfingerprint.
        let (bpm, bpm_conf) = estimate_bpm(&self.flux, self.sr / HOP_SIZE as f64);
        out.bpm = bpm;
        out.bpm_confidence = bpm_conf;

        let (key_idx, is_major, key_conf) = estimate_key(&self.global_chroma);
        out.key_index = key_idx;
        out.is_major = if is_major { 1 } else { 0 };
        out.key_confidence = key_conf;

        if self.valid_frames > 0 {
            let mean_centroid = (self.centroid_sum / self.valid_frames as f64).clamp(0.0, 1.0);
            let mean_flatness = (self.flatness_sum / self.valid_frames as f64).clamp(0.0, 1.0);
            let mean_high = (self.high_band_ratio_sum / self.valid_frames as f64).clamp(0.0, 1.0);

            out.energy = (mean_centroid * 1.4 + mean_high * 0.6).clamp(0.0, 1.0);
            out.acousticness = (1.0 - (mean_high * 1.1 + mean_flatness * 0.7)).clamp(0.0, 1.0);
            let tempo_factor = if bpm > 0.0 {
                (1.0 - ((bpm - 118.0).abs() / 80.0)).clamp(0.0, 1.0)
            } else {
                0.3
            };
            out.danceability = (0.65 * bpm_conf + 0.35 * tempo_factor).clamp(0.0, 1.0);
            let mode_bias = if is_major { 0.62 } else { 0.34 };
            out.valence = (0.5 * mode_bias
                + 0.3 * (mean_centroid * 1.6).clamp(0.0, 1.0)
                + 0.2 * tempo_factor)
                .clamp(0.0, 1.0);
        }

        if !self.chroma_frames.is_empty() {
            let count = FINGERPRINT_LEN.min(self.chroma_frames.len());
            out.fingerprint_count = count as u32;
            for i in 0..count {
                let start = i * self.chroma_frames.len() / count;
                let end = ((i + 1) * self.chroma_frames.len() / count).max(start + 1);
                let mut avg = [0.0_f64; 12];
                for fr in &self.chroma_frames[start..end] {
                    for b in 0..12 {
                        avg[b] += fr[b];
                    }
                }
                let mut bits: u32 = 0;
                for b in 0..12 {
                    if avg[b] > avg[(b + 1) % 12] {
                        bits |= 1 << b;
                    }
                    if avg[b] > avg[(b + 5) % 12] {
                        bits |= 1 << (12 + b);
                    }
                }
                for b in 0..8 {
                    if avg[b] + avg[b + 1] > avg[(b + 2) % 12] + avg[(b + 3) % 12] {
                        bits |= 1 << (24 + b);
                    }
                }
                out.fingerprint[i] = bits;
            }
        }

        let rms = (self.rms_sum / self.total_frames as f64).sqrt();
        let rms_db = if rms > 1e-8 {
            20.0 * rms.log10()
        } else {
            -80.0
        };
        let loudness_norm = ((rms_db + 36.0) / 30.0).clamp(0.0, 1.0);
        out.energy = (0.65 * loudness_norm + 0.35 * out.energy).clamp(0.0, 1.0);

        out
    }
}

/// Runs complete audio analysis on interleaved f32 PCM samples.
pub fn analyze_pcm(samples: &[f32], channels: usize, sample_rate: u32) -> AudioAnalysisOutput {
    let Some(mut analyzer) = StreamingAnalyzer::new(channels, sample_rate) else {
        return AudioAnalysisOutput::default();
    };
    analyzer.push(samples);
    analyzer.finish()
}

fn estimate_bpm(flux: &[f64], flux_rate: f64) -> (f64, f64) {
    if flux.len() < 32 || flux_rate <= 0.0 {
        return (0.0, 0.0);
    }
    let mean = flux.iter().sum::<f64>() / flux.len() as f64;
    let centered: Vec<f64> = flux.iter().map(|&x| (x - mean).max(0.0)).collect();
    let energy: f64 = centered.iter().map(|&x| x * x).sum();
    if energy <= 1e-12 {
        return (0.0, 0.0);
    }

    let min_lag = ((flux_rate * 60.0 / 200.0).floor() as usize).max(2);
    let max_lag = ((flux_rate * 60.0 / 60.0).ceil() as usize).min(centered.len() / 2);
    if max_lag <= min_lag {
        return (0.0, 0.0);
    }

    let mut ac_vals = vec![0.0_f64; max_lag + 1];
    for lag in min_lag..=max_lag {
        let mut s = 0.0;
        let limit = centered.len() - lag;
        for i in 0..limit {
            s += centered[i] * centered[i + lag];
        }
        ac_vals[lag] = s / energy;
    }

    let mut best_lag = min_lag;
    let mut best_score = 0.0_f64;
    for lag in min_lag..=max_lag {
        let norm = ac_vals[lag];
        let mut comb = norm;
        if lag * 2 <= max_lag {
            comb += 0.35 * ac_vals[lag * 2];
        }
        let cand_bpm = 60.0 * flux_rate / lag as f64;
        let prior = 1.0 - 0.20 * ((cand_bpm - 122.0) / 70.0).powi(2);
        let weighted = comb * prior.max(0.55);
        if weighted > best_score {
            best_score = weighted;
            best_lag = lag;
        }
    }

    let refined_lag = if best_lag > min_lag && best_lag < max_lag {
        let y0 = ac_vals[best_lag - 1];
        let y1 = ac_vals[best_lag];
        let y2 = ac_vals[best_lag + 1];
        let denom = y0 - 2.0 * y1 + y2;
        if denom.abs() > 1e-9 {
            let delta = (0.5 * (y0 - y2) / denom).clamp(-0.5, 0.5);
            best_lag as f64 + delta
        } else {
            best_lag as f64
        }
    } else {
        best_lag as f64
    };

    let bpm = (60.0 * flux_rate / refined_lag).clamp(60.0, 200.0);
    let conf = (ac_vals[best_lag] * 2.2).clamp(0.0, 1.0);
    (bpm, conf)
}

fn pearson_12(a: &[f64; 12], b: &[f64; 12]) -> f64 {
    let ma = a.iter().sum::<f64>() / 12.0;
    let mb = b.iter().sum::<f64>() / 12.0;
    let mut num = 0.0;
    let mut da = 0.0;
    let mut db = 0.0;
    for i in 0..12 {
        let xa = a[i] - ma;
        let xb = b[i] - mb;
        num += xa * xb;
        da += xa * xa;
        db += xb * xb;
    }
    let denom = (da * db).sqrt();
    if denom <= 1e-12 { 0.0 } else { num / denom }
}

fn estimate_key(chroma: &[f64; 12]) -> (i32, bool, f64) {
    let total: f64 = chroma.iter().sum();
    if total <= 1e-12 {
        return (-1, true, 0.0);
    }
    let mut best_key = 0i32;
    let mut best_major = true;
    let mut best_r = -2.0_f64;

    for root in 0..12 {
        let mut rotated = [0.0_f64; 12];
        for i in 0..12 {
            rotated[i] = chroma[(i + root) % 12];
        }
        let rmaj = pearson_12(&rotated, &MAJOR_PROFILE);
        if rmaj > best_r {
            best_r = rmaj;
            best_key = root as i32;
            best_major = true;
        }
        let rmin = pearson_12(&rotated, &MINOR_PROFILE);
        if rmin > best_r {
            best_r = rmin;
            best_key = root as i32;
            best_major = false;
        }
    }
    (best_key, best_major, best_r.clamp(0.0, 1.0))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn analyzes_sine_and_click_track() {
        let sr = 22050usize;
        let total = sr * 4;
        let mut pcm = vec![0.0_f32; total];
        let freqs = [261.63_f64, 329.63, 392.00];
        let beat_samples = sr / 2;
        for (i, sample) in pcm.iter_mut().enumerate().take(total - sr / 2).skip(sr / 2) {
            let t = i as f64 / sr as f64;
            let mut v = 0.0;
            for &f in &freqs {
                v += 0.12 * (2.0 * PI * f * t).sin();
            }
            let pos_in_beat = (i - sr / 2) % beat_samples;
            if pos_in_beat < 300 {
                let env = 1.0 - (pos_in_beat as f64 / 300.0);
                v += 0.45 * env * (2.0 * PI * 1200.0 * t).sin();
            }
            *sample = v as f32;
        }
        let res = analyze_pcm(&pcm, 1, sr as u32);
        assert!(res.duration_ms >= 3990 && res.duration_ms <= 4010);
        assert!(
            res.loudness_lufs > -25.0 && res.loudness_lufs < -5.0,
            "lufs={}",
            res.loudness_lufs
        );
        assert!(
            res.fade_in_ms >= 400 && res.fade_in_ms <= 700,
            "fade_in={}",
            res.fade_in_ms
        );
        assert!(
            res.fade_out_ms >= 3300 && res.fade_out_ms <= 3700,
            "fade_out={}",
            res.fade_out_ms
        );
        assert!((res.bpm - 120.0).abs() < 4.0, "bpm={}", res.bpm);
        assert_eq!(
            res.key_index, 0,
            "expected C major, got key={} major={}",
            res.key_index, res.is_major
        );
        assert_eq!(res.is_major, 1);
        assert!(res.waveform_peaks[0] < 10);
        assert!(res.waveform_peaks[64] > 100);
        assert!(res.fingerprint_count > 10);
    }

    #[test]
    fn streaming_matches_oneshot_48khz_stereo() {
        let sr = 48000usize;
        let frames = sr * 2;
        let mut pcm = vec![0.0_f32; frames * 2];
        for i in 0..frames {
            let t = i as f64 / sr as f64;
            let l = (0.3 * (2.0 * PI * 440.0 * t).sin()) as f32;
            let r = (0.25 * (2.0 * PI * 554.37 * t).sin()) as f32;
            pcm[i * 2] = l;
            pcm[i * 2 + 1] = r;
        }
        let oneshot = analyze_pcm(&pcm, 2, sr as u32);
        let mut stream = StreamingAnalyzer::new(2, sr as u32).unwrap();
        // Feed in odd-sized frame chunks to verify streaming boundary invariance.
        for chunk in pcm.chunks(517 * 2) {
            stream.push(chunk);
        }
        let streamed = stream.finish();
        assert!((oneshot.loudness_lufs - streamed.loudness_lufs).abs() < 1e-9);
        assert!((oneshot.true_peak_dbtp - streamed.true_peak_dbtp).abs() < 1e-9);
        assert_eq!(oneshot.duration_ms, streamed.duration_ms);
        assert_eq!(oneshot.key_index, streamed.key_index);
        assert_eq!(oneshot.fingerprint, streamed.fingerprint);
        assert_eq!(oneshot.waveform_peaks, streamed.waveform_peaks);
    }
}
