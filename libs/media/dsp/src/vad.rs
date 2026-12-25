//! Silero VAD v5 (16 kHz) inference with SIMD128-friendly channel-major packing.
//!
//! Layout optimization: activations are stored time-major `[t][ch]` with channel
//! counts padded to multiples of 4 (132 for the 129-bin STFT, 128/64/64 for the
//! conv stages). Each 1D convolution tap and STFT/LSTM inner loop becomes a
//! contiguous 4-wide `f32x4` dot product with zero strided loads.

pub const WINDOW_SIZE: usize = 512;
pub const CONTEXT_SIZE: usize = 64;
pub const HIDDEN: usize = 128;

const N_FFT: usize = 256;
const HOP: usize = 128;
const BINS: usize = N_FFT / 2 + 1; // 129
const BINS_PAD: usize = 132; // multiple of 4 >= BINS
const PAD_RIGHT: usize = 64;
const FRAMES: usize = (CONTEXT_SIZE + WINDOW_SIZE + PAD_RIGHT - N_FFT) / HOP + 1; // 4

const EXPECTED: [(&str, &[u32]); 15] = [
    (
        "model.stft.forward_basis_buffer",
        &[2 * BINS as u32, 1, N_FFT as u32],
    ),
    (
        "model.encoder.0.reparam_conv.weight",
        &[128, BINS as u32, 3],
    ),
    ("model.encoder.0.reparam_conv.bias", &[128]),
    ("model.encoder.1.reparam_conv.weight", &[64, 128, 3]),
    ("model.encoder.1.reparam_conv.bias", &[64]),
    ("model.encoder.2.reparam_conv.weight", &[64, 64, 3]),
    ("model.encoder.2.reparam_conv.bias", &[64]),
    ("model.encoder.3.reparam_conv.weight", &[128, 64, 3]),
    ("model.encoder.3.reparam_conv.bias", &[128]),
    (
        "model.decoder.rnn.weight_ih",
        &[4 * HIDDEN as u32, HIDDEN as u32],
    ),
    (
        "model.decoder.rnn.weight_hh",
        &[4 * HIDDEN as u32, HIDDEN as u32],
    ),
    ("model.decoder.rnn.bias_ih", &[4 * HIDDEN as u32]),
    ("model.decoder.rnn.bias_hh", &[4 * HIDDEN as u32]),
    ("model.decoder.decoder.2.weight", &[1, HIDDEN as u32, 1]),
    ("model.decoder.decoder.2.bias", &[1]),
];

struct ConvLayer {
    in_pad: usize,
    out_ch: usize,
    stride: usize,
    /// Packed as `[out_ch][3 * in_pad]` so each 3-tap window across contiguous
    /// `[t][in_pad]` frames is a single contiguous dot product of length `3 * in_pad`!
    w: Vec<f32>,
    b: Vec<f32>,
}

pub struct Model {
    basis: Vec<f32>, // [2 * BINS][N_FFT]
    encoder: [ConvLayer; 4],
    w_in: Vec<f32>,  // [4 * HIDDEN][HIDDEN]
    w_hid: Vec<f32>, // [4 * HIDDEN][HIDDEN]
    bias: Vec<f32>,  // [4 * HIDDEN]
    dec: Vec<f32>,   // [HIDDEN]
    dec_bias: f32,
}

impl Model {
    pub fn parse(mut b: &[u8]) -> Result<Self, &'static str> {
        if b.len() < 8 || &b[..4] != b"SVAD" {
            return Err("bad magic");
        }
        let n = u32::from_le_bytes(b[4..8].try_into().unwrap()) as usize;
        if n != EXPECTED.len() {
            return Err("bad tensor count");
        }
        b = &b[8..];

        let mut tensors: Vec<Vec<f32>> = Vec::with_capacity(n);
        for (want_name, want_dims) in EXPECTED {
            if b.len() < 2 {
                return Err("truncated");
            }
            let name_len = u16::from_le_bytes(b[..2].try_into().unwrap()) as usize;
            if b.len() < 3 + name_len {
                return Err("truncated");
            }
            let name = std::str::from_utf8(&b[2..2 + name_len]).map_err(|_| "bad utf8")?;
            let nd = b[2 + name_len] as usize;
            b = &b[3 + name_len..];
            if b.len() < 4 * nd {
                return Err("truncated");
            }
            let mut dims = Vec::with_capacity(nd);
            let mut size = 1usize;
            for j in 0..nd {
                let d = u32::from_le_bytes(b[4 * j..4 * j + 4].try_into().unwrap());
                dims.push(d);
                size = size.checked_mul(d as usize).ok_or("overflow")?;
            }
            b = &b[4 * nd..];
            if name != want_name || dims.as_slice() != want_dims {
                return Err("tensor mismatch");
            }
            if b.len() < 4 * size {
                return Err("truncated");
            }
            let mut vals = Vec::with_capacity(size);
            let (chunks, _) = b[..4 * size].as_chunks::<4>();
            for chunk in chunks {
                vals.push(f32::from_le_bytes(*chunk));
            }
            b = &b[4 * size..];
            tensors.push(vals);
        }
        if !b.is_empty() {
            return Err("trailing data");
        }

        let mut iter = tensors.into_iter();
        let basis = iter.next().unwrap();
        let c0_w = iter.next().unwrap();
        let c0_b = iter.next().unwrap();
        let c1_w = iter.next().unwrap();
        let c1_b = iter.next().unwrap();
        let c2_w = iter.next().unwrap();
        let c2_b = iter.next().unwrap();
        let c3_w = iter.next().unwrap();
        let c3_b = iter.next().unwrap();
        let w_in = iter.next().unwrap();
        let w_hid = iter.next().unwrap();
        let bias_ih = iter.next().unwrap();
        let bias_hh = iter.next().unwrap();
        let dec = iter.next().unwrap();
        let dec_bias = iter.next().unwrap()[0];

        let bias: Vec<f32> = bias_ih.iter().zip(&bias_hh).map(|(a, b)| a + b).collect();

        let encoder = [
            pack_conv(BINS, BINS_PAD, 128, 1, &c0_w, c0_b),
            pack_conv(128, 128, 64, 2, &c1_w, c1_b),
            pack_conv(64, 64, 64, 2, &c2_w, c2_b),
            pack_conv(64, 64, 128, 1, &c3_w, c3_b),
        ];

        Ok(Self {
            basis,
            encoder,
            w_in,
            w_hid,
            bias,
            dec,
            dec_bias,
        })
    }

    pub fn features_batch(&self, samples: &[f32], num_windows: usize, feats_out: &mut [f32]) {
        let mut scratch = Scratch::new();
        for w in 0..num_windows {
            let x = &samples[w * WINDOW_SIZE..w * WINDOW_SIZE + CONTEXT_SIZE + WINDOW_SIZE];
            let dst = &mut feats_out[w * HIDDEN..(w + 1) * HIDDEN];
            self.features_one(x, dst, &mut scratch);
        }
    }

    pub fn step_batch(
        &self,
        feats: &[f32],
        num_windows: usize,
        h: &mut [f32],
        c: &mut [f32],
        probs_out: &mut [f32],
    ) {
        for w in 0..num_windows {
            let x = &feats[w * HIDDEN..(w + 1) * HIDDEN];
            probs_out[w] = self.step(x, h, c);
        }
    }

    pub fn process_block(
        &self,
        samples: &[f32],
        num_windows: usize,
        h: &mut [f32],
        c: &mut [f32],
        probs_out: &mut [f32],
    ) {
        let mut scratch = Scratch::new();
        let mut feat = [0.0f32; HIDDEN];
        for w in 0..num_windows {
            let x = &samples[w * WINDOW_SIZE..w * WINDOW_SIZE + CONTEXT_SIZE + WINDOW_SIZE];
            self.features_one(x, &mut feat, &mut scratch);
            probs_out[w] = self.step(&feat, h, c);
        }
    }

    fn features_one(&self, x: &[f32], out: &mut [f32], s: &mut Scratch) {
        let n = CONTEXT_SIZE + WINDOW_SIZE;
        s.padded[..n].copy_from_slice(x);
        for i in 0..PAD_RIGHT {
            s.padded[n + i] = x[n - 2 - i];
        }

        // STFT magnitudes in time-major layout `[FRAMES + 2][BINS_PAD]` with
        // frame 0 and frame FRAMES+1 zero-padded for conv0.
        s.mag.fill(0.0);
        for t in 0..FRAMES {
            let seg = &s.padded[t * HOP..t * HOP + N_FFT];
            let frame_dst = &mut s.mag[(t + 1) * BINS_PAD..(t + 2) * BINS_PAD];
            for (f, dst) in frame_dst.iter_mut().enumerate().take(BINS) {
                let re = &self.basis[f * N_FFT..(f + 1) * N_FFT];
                let im = &self.basis[(f + BINS) * N_FFT..(f + BINS + 1) * N_FFT];
                let r = dot_f32(re, seg);
                let i = dot_f32(im, seg);
                *dst = (r * r + i * i).sqrt();
            }
        }

        // Layer 0: [FRAMES + 2][BINS_PAD] -> [4 + 2][128]
        s.buf1.fill(0.0);
        self.encoder[0].apply(&s.mag, FRAMES, &mut s.buf1, true);
        // Layer 1: [4 + 2][128] -> [2 + 2][64]
        s.buf2.fill(0.0);
        self.encoder[1].apply(&s.buf1, 4, &mut s.buf2, true);
        // Layer 2: [2 + 2][64] -> [1 + 2][64]
        s.buf3.fill(0.0);
        self.encoder[2].apply(&s.buf2, 2, &mut s.buf3, true);
        // Layer 3: [1 + 2][64] -> [1][128] (unpadded, directly into `out`)
        self.encoder[3].apply(&s.buf3, 1, out, false);
    }

    fn step(&self, x: &[f32], h: &mut [f32], c: &mut [f32]) -> f32 {
        let mut gates = [0.0f32; 4 * HIDDEN];
        for (g, gate) in gates.iter_mut().enumerate() {
            let wi = &self.w_in[g * HIDDEN..(g + 1) * HIDDEN];
            let wh = &self.w_hid[g * HIDDEN..(g + 1) * HIDDEN];
            *gate = self.bias[g] + dot_f32(wi, x) + dot_f32(wh, h);
        }
        let mut s = self.dec_bias;
        for j in 0..HIDDEN {
            let ig = sigmoid(gates[j]);
            let fg = sigmoid(gates[HIDDEN + j]);
            let gg = (gates[2 * HIDDEN + j] as f64).tanh() as f32;
            let og = sigmoid(gates[3 * HIDDEN + j]);
            let cj = fg * c[j] + ig * gg;
            let hj = og * (cj as f64).tanh() as f32;
            c[j] = cj;
            h[j] = hj;
            s += self.dec[j] * hj.max(0.0);
        }
        sigmoid(s)
    }
}

struct Scratch {
    padded: [f32; CONTEXT_SIZE + WINDOW_SIZE + PAD_RIGHT],
    mag: [f32; (FRAMES + 2) * BINS_PAD],
    buf1: [f32; (4 + 2) * 128],
    buf2: [f32; (2 + 2) * 64],
    buf3: [f32; (1 + 2) * 64],
}

impl Scratch {
    fn new() -> Self {
        Self {
            padded: [0.0; CONTEXT_SIZE + WINDOW_SIZE + PAD_RIGHT],
            mag: [0.0; (FRAMES + 2) * BINS_PAD],
            buf1: [0.0; (4 + 2) * 128],
            buf2: [0.0; (2 + 2) * 64],
            buf3: [0.0; (1 + 2) * 64],
        }
    }
}

/// Repacks `[out_ch][in_ch][3]` into `[out_ch][3][in_pad]` so each 3-frame
/// convolution window is a single contiguous dot product of `3 * in_pad` f32s.
fn pack_conv(
    in_ch: usize,
    in_pad: usize,
    out_ch: usize,
    stride: usize,
    raw_w: &[f32],
    b: Vec<f32>,
) -> ConvLayer {
    let tap_len = 3 * in_pad;
    let mut w = vec![0.0f32; out_ch * tap_len];
    for o in 0..out_ch {
        for ch in 0..in_ch {
            let src = &raw_w[(o * in_ch + ch) * 3..(o * in_ch + ch + 1) * 3];
            w[o * tap_len + ch] = src[0];
            w[o * tap_len + in_pad + ch] = src[1];
            w[o * tap_len + 2 * in_pad + ch] = src[2];
        }
    }
    ConvLayer {
        in_pad,
        out_ch,
        stride,
        w,
        b,
    }
}

impl ConvLayer {
    fn apply(&self, input: &[f32], in_len: usize, dst: &mut [f32], pad_dst: bool) {
        let out_len = (in_len + 2 - 3) / self.stride + 1;
        let tap_len = 3 * self.in_pad;
        let dst_off = usize::from(pad_dst);
        for t in 0..out_len {
            let p = t * self.stride;
            let x_slice = &input[p * self.in_pad..p * self.in_pad + tap_len];
            let out_row = &mut dst[(t + dst_off) * self.out_ch..(t + dst_off + 1) * self.out_ch];
            for (o, out_val) in out_row.iter_mut().enumerate() {
                let w_slice = &self.w[o * tap_len..(o + 1) * tap_len];
                let sum = self.b[o] + dot_f32(w_slice, x_slice);
                *out_val = sum.max(0.0);
            }
        }
    }
}

#[inline(always)]
fn sigmoid(x: f32) -> f32 {
    (1.0 / (1.0 + (-(x as f64)).exp())) as f32
}

/// Contiguous f32 dot product; lengths are always multiples of 4.
/// Uses explicit wasm32 SIMD128 intrinsics when targeting wasm32+simd128.
#[inline(always)]
fn dot_f32(a: &[f32], b: &[f32]) -> f32 {
    debug_assert_eq!(a.len(), b.len());
    #[cfg(all(target_arch = "wasm32", target_feature = "simd128"))]
    {
        use core::arch::wasm32::*;
        let len = a.len();
        let mut acc0 = f32x4_splat(0.0);
        let mut acc1 = f32x4_splat(0.0);
        let mut i = 0;
        let ap = a.as_ptr();
        let bp = b.as_ptr();
        while i + 8 <= len {
            unsafe {
                let va0 = v128_load(ap.add(i) as *const v128);
                let vb0 = v128_load(bp.add(i) as *const v128);
                let va1 = v128_load(ap.add(i + 4) as *const v128);
                let vb1 = v128_load(bp.add(i + 4) as *const v128);
                acc0 = f32x4_add(acc0, f32x4_mul(va0, vb0));
                acc1 = f32x4_add(acc1, f32x4_mul(va1, vb1));
            }
            i += 8;
        }
        while i + 4 <= len {
            unsafe {
                let va = v128_load(ap.add(i) as *const v128);
                let vb = v128_load(bp.add(i) as *const v128);
                acc0 = f32x4_add(acc0, f32x4_mul(va, vb));
            }
            i += 4;
        }
        let sum = f32x4_add(acc0, acc1);
        let mut total = f32x4_extract_lane::<0>(sum)
            + f32x4_extract_lane::<1>(sum)
            + f32x4_extract_lane::<2>(sum)
            + f32x4_extract_lane::<3>(sum);
        while i < len {
            total += a[i] * b[i];
            i += 1;
        }
        total
    }
    #[cfg(not(all(target_arch = "wasm32", target_feature = "simd128")))]
    {
        let mut s0 = 0.0f32;
        let mut s1 = 0.0f32;
        let mut s2 = 0.0f32;
        let mut s3 = 0.0f32;
        let (chunks_a, rem_a) = a.as_chunks::<4>();
        let (chunks_b, rem_b) = b.as_chunks::<4>();
        for (ca, cb) in chunks_a.iter().zip(chunks_b.iter()) {
            s0 += ca[0] * cb[0];
            s1 += ca[1] * cb[1];
            s2 += ca[2] * cb[2];
            s3 += ca[3] * cb[3];
        }
        let mut total = (s0 + s1) + (s2 + s3);
        for (&x, &y) in rem_a.iter().zip(rem_b) {
            total += x * y;
        }
        total
    }
}
