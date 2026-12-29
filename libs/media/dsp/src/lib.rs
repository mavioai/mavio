//! SIMD-accelerated Silero VAD and subtitle alignment DSP for Mavio's
//! `libs/media` package. Compiled to `wasm32-unknown-unknown` with `+simd128`
//! and executed in-process on wazero with zero CGO.

mod audio_analysis;
mod subsync;
mod vad;

use std::alloc::{Layout, alloc, dealloc};
use std::cell::RefCell;
use std::slice;

thread_local! {
    static VAD_MODEL: RefCell<Option<vad::Model>> = const { RefCell::new(None) };
    static SUBSYNC_CTX: RefCell<subsync::Context> = RefCell::new(subsync::Context::new());
    static AUDIO_STREAM: RefCell<Option<audio_analysis::StreamingAnalyzer>> = const { RefCell::new(None) };
}

const ALIGN: usize = 16;

/// Allocates a 16-byte-aligned buffer of `len` bytes inside linear memory.
///
/// # Safety
/// Caller must eventually release the returned pointer with [`dsp_dealloc`]
/// passing the exact same `len`.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dsp_alloc(len: usize) -> *mut u8 {
    if len == 0 {
        return std::ptr::null_mut();
    }
    let Ok(layout) = Layout::from_size_align(len, ALIGN) else {
        return std::ptr::null_mut();
    };
    unsafe { alloc(layout) }
}

/// Releases a buffer previously returned by [`dsp_alloc`].
///
/// # Safety
/// `ptr` must have been returned by `dsp_alloc(len)` and not freed already.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dsp_dealloc(ptr: *mut u8, len: usize) {
    if ptr.is_null() || len == 0 {
        return;
    }
    if let Ok(layout) = Layout::from_size_align(len, ALIGN) {
        unsafe { dealloc(ptr, layout) };
    }
}

/// Parses and caches Silero VAD weights (`SVAD` binary format).
/// Returns 0 on success, -1 on invalid data.
///
/// # Safety
/// `ptr` must point to `len` readable bytes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn vad_load(ptr: *const u8, len: usize) -> i32 {
    if ptr.is_null() || len == 0 {
        return -1;
    }
    let bytes = unsafe { slice::from_raw_parts(ptr, len) };
    match vad::Model::parse(bytes) {
        Ok(model) => {
            VAD_MODEL.with(|cell| {
                *cell.borrow_mut() = Some(model);
            });
            0
        }
        Err(_) => -1,
    }
}

/// Computes encoder features for `num_windows` consecutive 512-sample windows.
/// `samples_ptr` must hold `64 + num_windows * 512` `f32` values.
/// `feats_out_ptr` must hold `num_windows * 128` `f32` values.
///
/// # Safety
/// Pointers must be valid for their respective lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn vad_features_batch(
    samples_ptr: *const f32,
    num_windows: usize,
    feats_out_ptr: *mut f32,
) -> i32 {
    if num_windows == 0 {
        return 0;
    }
    if samples_ptr.is_null() || feats_out_ptr.is_null() {
        return -1;
    }
    let samples = unsafe {
        slice::from_raw_parts(
            samples_ptr,
            vad::CONTEXT_SIZE + num_windows * vad::WINDOW_SIZE,
        )
    };
    let feats_out = unsafe { slice::from_raw_parts_mut(feats_out_ptr, num_windows * vad::HIDDEN) };

    VAD_MODEL.with(|cell| {
        let borrow = cell.borrow();
        let Some(model) = borrow.as_ref() else {
            return -2;
        };
        model.features_batch(samples, num_windows, feats_out);
        0
    })
}

/// Runs the sequential LSTM + decoder over `num_windows` feature vectors,
/// updating `h` and `c` (`128` f32s each) in place and writing probabilities
/// to `probs_out_ptr` (`num_windows` f32s).
///
/// # Safety
/// Pointers must be valid for their respective lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn vad_step_batch(
    feats_ptr: *const f32,
    num_windows: usize,
    h_ptr: *mut f32,
    c_ptr: *mut f32,
    probs_out_ptr: *mut f32,
) -> i32 {
    if num_windows == 0 {
        return 0;
    }
    if feats_ptr.is_null() || h_ptr.is_null() || c_ptr.is_null() || probs_out_ptr.is_null() {
        return -1;
    }
    let feats = unsafe { slice::from_raw_parts(feats_ptr, num_windows * vad::HIDDEN) };
    let h = unsafe { slice::from_raw_parts_mut(h_ptr, vad::HIDDEN) };
    let c = unsafe { slice::from_raw_parts_mut(c_ptr, vad::HIDDEN) };
    let probs = unsafe { slice::from_raw_parts_mut(probs_out_ptr, num_windows) };

    VAD_MODEL.with(|cell| {
        let borrow = cell.borrow();
        let Some(model) = borrow.as_ref() else {
            return -2;
        };
        model.step_batch(feats, num_windows, h, c, probs);
        0
    })
}

/// Runs encoder + LSTM + decoder for `num_windows` windows in a single call.
///
/// # Safety
/// Pointers must be valid for their respective lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn vad_process_block(
    samples_ptr: *const f32,
    num_windows: usize,
    h_ptr: *mut f32,
    c_ptr: *mut f32,
    probs_out_ptr: *mut f32,
) -> i32 {
    if num_windows == 0 {
        return 0;
    }
    if samples_ptr.is_null() || h_ptr.is_null() || c_ptr.is_null() || probs_out_ptr.is_null() {
        return -1;
    }
    let samples = unsafe {
        slice::from_raw_parts(
            samples_ptr,
            vad::CONTEXT_SIZE + num_windows * vad::WINDOW_SIZE,
        )
    };
    let h = unsafe { slice::from_raw_parts_mut(h_ptr, vad::HIDDEN) };
    let c = unsafe { slice::from_raw_parts_mut(c_ptr, vad::HIDDEN) };
    let probs = unsafe { slice::from_raw_parts_mut(probs_out_ptr, num_windows) };

    VAD_MODEL.with(|cell| {
        let borrow = cell.borrow();
        let Some(model) = borrow.as_ref() else {
            return -2;
        };
        model.process_block(samples, num_windows, h, c, probs);
        0
    })
}

/// Computes the best cross-correlation offset and score for `(ref_speech, sub_speech)`
/// within `(-max_offset, max_offset]` (unbounded when `max_offset < 0`).
/// Caches the reference spectrum across calls with the same `ref_id` and FFT size.
/// Returns 1 when an alignment was found, 0 when none, negative on error.
///
/// # Safety
/// Pointers must be valid for their respective lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn subsync_correlate_best(
    ref_ptr: *const f32,
    ref_len: usize,
    sub_ptr: *const f32,
    sub_len: usize,
    max_offset: i32,
    ref_id: u64,
    out_offset_ptr: *mut i32,
    out_score_ptr: *mut f64,
) -> i32 {
    if ref_len == 0 || sub_len == 0 {
        return 0;
    }
    if ref_ptr.is_null() || sub_ptr.is_null() || out_offset_ptr.is_null() || out_score_ptr.is_null()
    {
        return -1;
    }
    let ref_s = unsafe { slice::from_raw_parts(ref_ptr, ref_len) };
    let sub_s = unsafe { slice::from_raw_parts(sub_ptr, sub_len) };

    SUBSYNC_CTX.with(|cell| {
        let mut ctx = cell.borrow_mut();
        match ctx.correlate_best(ref_id, ref_s, sub_s, max_offset) {
            Some((offset, score)) => {
                unsafe {
                    *out_offset_ptr = offset;
                    *out_score_ptr = score;
                }
                1
            }
            None => 0,
        }
    })
}

/// Computes the full circular cross-correlation array of length `n` (next power of
/// two >= `ref_len + sub_len - 1`) into `out_ptr`. Returns `n` as i32 or -1 on error.
///
/// # Safety
/// Pointers must be valid for their respective lengths.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn subsync_correlate_full(
    ref_ptr: *const f32,
    ref_len: usize,
    sub_ptr: *const f32,
    sub_len: usize,
    out_ptr: *mut f64,
    out_cap: usize,
) -> i32 {
    if ref_len == 0 || sub_len == 0 || ref_ptr.is_null() || sub_ptr.is_null() || out_ptr.is_null() {
        return -1;
    }
    let ref_s = unsafe { slice::from_raw_parts(ref_ptr, ref_len) };
    let sub_s = unsafe { slice::from_raw_parts(sub_ptr, sub_len) };
    let out = unsafe { slice::from_raw_parts_mut(out_ptr, out_cap) };

    SUBSYNC_CTX.with(|cell| {
        let mut ctx = cell.borrow_mut();
        match ctx.correlate_full(ref_s, sub_s, out) {
            Some(n) => n as i32,
            None => -1,
        }
    })
}

/// Runs EBU R128 loudness, fade-in/fade-out edges, BPM, key, energy/mood descriptors,
/// 128-bin waveform peaks, and acoustic chroma subfingerprints on interleaved f32 PCM.
/// Writes an `AudioAnalysisOutput` struct directly to `out_ptr`.
/// Returns 0 on success, negative on error.
///
/// # Safety
/// `samples_ptr` must hold `total_samples` f32 values; `out_ptr` must point to a valid
/// writable `AudioAnalysisOutput` buffer.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn audio_analyze_pcm(
    samples_ptr: *const f32,
    total_samples: usize,
    channels: u32,
    sample_rate: u32,
    out_ptr: *mut audio_analysis::AudioAnalysisOutput,
) -> i32 {
    if samples_ptr.is_null() || out_ptr.is_null() || total_samples == 0 || channels == 0 {
        return -1;
    }
    let samples = unsafe { slice::from_raw_parts(samples_ptr, total_samples) };
    let res = audio_analysis::analyze_pcm(samples, channels as usize, sample_rate);
    unsafe {
        *out_ptr = res;
    }
    0
}

/// Initializes a stateful streaming audio analyzer inside this WASM instance.
/// Returns 0 on success, -1 on invalid parameters.
#[unsafe(no_mangle)]
pub extern "C" fn audio_analyze_init(channels: u32, sample_rate: u32) -> i32 {
    match audio_analysis::StreamingAnalyzer::new(channels as usize, sample_rate) {
        Some(analyzer) => {
            AUDIO_STREAM.with(|cell| {
                *cell.borrow_mut() = Some(analyzer);
            });
            0
        }
        None => -1,
    }
}

/// Pushes a chunk of interleaved f32 PCM samples into the active streaming analyzer.
/// Returns 0 on success, negative on error.
///
/// # Safety
/// `samples_ptr` must hold `total_samples` readable f32 values.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn audio_analyze_push(samples_ptr: *const f32, total_samples: usize) -> i32 {
    if total_samples == 0 {
        return 0;
    }
    if samples_ptr.is_null() {
        return -1;
    }
    let samples = unsafe { slice::from_raw_parts(samples_ptr, total_samples) };
    AUDIO_STREAM.with(|cell| {
        let mut borrow = cell.borrow_mut();
        let Some(analyzer) = borrow.as_mut() else {
            return -2;
        };
        analyzer.push(samples);
        0
    })
}

/// Finalizes the active streaming analyzer, writes `AudioAnalysisOutput` to `out_ptr`,
/// and drops internal streaming buffers. Returns 0 on success, negative on error.
///
/// # Safety
/// `out_ptr` must point to a valid writable `AudioAnalysisOutput` buffer.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn audio_analyze_finish(
    out_ptr: *mut audio_analysis::AudioAnalysisOutput,
) -> i32 {
    if out_ptr.is_null() {
        return -1;
    }
    AUDIO_STREAM.with(|cell| {
        let Some(analyzer) = cell.borrow_mut().take() else {
            return -2;
        };
        let res = analyzer.finish();
        unsafe {
            *out_ptr = res;
        }
        0
    })
}
