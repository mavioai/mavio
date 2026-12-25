//! Fast real-FFT cross-correlation for subtitle alignment (`libs/media/subsync`).
//!
//! Uses `realfft` (`rustfft` under the hood) with cached reference spectra so
//! testing multiple frame-rate ratios and golden-section search steps against
//! the same reference speech reuses the reference FFT without recomputing it.

use realfft::RealFftPlanner;
use realfft::num_complex::Complex;

pub struct Context {
    planner: RealFftPlanner<f64>,
    cached_ref_id: u64,
    cached_ref_len: usize,
    cached_fft_len: usize,
    ref_spec: Vec<Complex<f64>>,
    sub_buf: Vec<f64>,
    sub_spec: Vec<Complex<f64>>,
    out_buf: Vec<f64>,
    scratch_fwd: Vec<Complex<f64>>,
    scratch_inv: Vec<Complex<f64>>,
}

impl Context {
    pub fn new() -> Self {
        Self {
            planner: RealFftPlanner::new(),
            cached_ref_id: 0,
            cached_ref_len: 0,
            cached_fft_len: 0,
            ref_spec: Vec::new(),
            sub_buf: Vec::new(),
            sub_spec: Vec::new(),
            out_buf: Vec::new(),
            scratch_fwd: Vec::new(),
            scratch_inv: Vec::new(),
        }
    }

    fn compute_into_out(&mut self, ref_id: u64, ref_s: &[f32], sub_s: &[f32]) -> usize {
        let min_len = ref_s.len() + sub_s.len() - 1;
        let n = min_len.next_power_of_two().max(2);
        let spec_len = n / 2 + 1;

        let r2c = self.planner.plan_fft_forward(n);
        let c2r = self.planner.plan_fft_inverse(n);

        if self.scratch_fwd.len() < r2c.get_scratch_len() {
            self.scratch_fwd
                .resize(r2c.get_scratch_len(), Complex::new(0.0, 0.0));
        }
        if self.scratch_inv.len() < c2r.get_scratch_len() {
            self.scratch_inv
                .resize(c2r.get_scratch_len(), Complex::new(0.0, 0.0));
        }

        // Reuse reference spectrum when ref_id != 0 matches and FFT size is unchanged.
        if ref_id == 0
            || self.cached_ref_id != ref_id
            || self.cached_ref_len != ref_s.len()
            || self.cached_fft_len != n
        {
            self.sub_buf.clear();
            self.sub_buf.resize(n, 0.0);
            for (dst, &v) in self.sub_buf.iter_mut().zip(ref_s.iter()) {
                *dst = 2.0 * (v as f64) - 1.0;
            }
            self.ref_spec.resize(spec_len, Complex::new(0.0, 0.0));
            let _ = r2c.process_with_scratch(
                &mut self.sub_buf,
                &mut self.ref_spec,
                &mut self.scratch_fwd,
            );
            self.cached_ref_id = ref_id;
            self.cached_ref_len = ref_s.len();
            self.cached_fft_len = n;
        }

        self.sub_buf.clear();
        self.sub_buf.resize(n, 0.0);
        for (dst, &v) in self.sub_buf.iter_mut().zip(sub_s.iter()) {
            *dst = 2.0 * (v as f64) - 1.0;
        }
        self.sub_spec.resize(spec_len, Complex::new(0.0, 0.0));
        let _ =
            r2c.process_with_scratch(&mut self.sub_buf, &mut self.sub_spec, &mut self.scratch_fwd);

        // Cross-correlation spectrum: R[k] * conj(S[k]).
        for (s, &r) in self.sub_spec.iter_mut().zip(self.ref_spec.iter()) {
            *s = r * s.conj();
        }
        // Real-valued DC and Nyquist bins must have zero imaginary part for c2r.
        self.sub_spec[0].im = 0.0;
        self.sub_spec[spec_len - 1].im = 0.0;

        self.out_buf.resize(n, 0.0);
        let _ =
            c2r.process_with_scratch(&mut self.sub_spec, &mut self.out_buf, &mut self.scratch_inv);
        n
    }

    pub fn correlate_best(
        &mut self,
        ref_id: u64,
        ref_s: &[f32],
        sub_s: &[f32],
        max_offset: i32,
    ) -> Option<(i32, f64)> {
        let n = self.compute_into_out(ref_id, ref_s, sub_s);
        let inv_n = 1.0 / (n as f64);

        let mut lo = -((sub_s.len() as i32) - 1);
        let mut hi = (ref_s.len() as i32) - 1;
        if max_offset >= 0 {
            lo = lo.max(-max_offset + 1);
            hi = hi.min(max_offset);
        }
        if lo > hi {
            return None;
        }

        let n_i32 = n as i32;
        let mut best_offset = 0i32;
        let mut best_score = f64::NEG_INFINITY;
        let mut found = false;

        // Scan from hi down to lo so ties pick the largest offset, matching ffsubsync.
        let mut o = hi;
        while o >= lo {
            let idx = (o.rem_euclid(n_i32)) as usize;
            let score = self.out_buf[idx] * inv_n;
            if score > best_score {
                best_score = score;
                best_offset = o;
                found = true;
            }
            o -= 1;
        }

        if found {
            Some((best_offset, best_score))
        } else {
            None
        }
    }

    pub fn correlate_full(
        &mut self,
        ref_s: &[f32],
        sub_s: &[f32],
        out: &mut [f64],
    ) -> Option<usize> {
        let n = (ref_s.len() + sub_s.len() - 1).next_power_of_two().max(2);
        if out.len() < n {
            return None;
        }
        self.compute_into_out(0, ref_s, sub_s);
        let inv_n = 1.0 / (n as f64);
        for (dst, &val) in out[..n].iter_mut().zip(self.out_buf[..n].iter()) {
            *dst = val * inv_n;
        }
        Some(n)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn correlate_shifted_impulse() {
        let mut ref_s = vec![0.0f32; 64];
        let mut sub_s = vec![0.0f32; 64];
        ref_s[20..30].fill(1.0);
        sub_s[12..22].fill(1.0);
        let mut ctx = Context::new();
        let (off, score) = ctx.correlate_best(1, &ref_s, &sub_s, -1).unwrap();
        assert_eq!(off, 8);
        assert!((score - 56.0).abs() < 1e-6, "score={score}");
    }
}
