"""Optional ONNX vocal separation (MDX-Net Kim_Vocal_2) for noisy or
heavy-BGM audio before Whisper transcription.

Uses only numpy (STFT/ISTFT) and onnxruntime (already bundled for the MMS
forced aligner), keeping plugin packaging free of PyTorch or audio-separator
dependencies. The model is downloaded on demand when vocal separation is
requested and released after an idle period.
"""

import threading
from pathlib import Path
from typing import Any, cast

import numpy as np

# Model file and its release URL (UVR5 public MDX-Net vocal model, ~67 MB).
VOCAL_MODEL_FILE = "Kim_Vocal_2.onnx"
VOCAL_MODEL_URL = (
    "https://github.com/TRvlvr/model_repo/releases/download/all_public_uvr_models/Kim_Vocal_2.onnx"
)

# Audio rates: Mavio's host audio is 16 kHz mono; Kim_Vocal_2 expects 44.1 kHz stereo.
_IN_RATE = 16000
_MODEL_RATE = 44100

# Kim_Vocal_2 MDX-Net STFT parameters.
_N_FFT = 7680
_HOP = 1024
_DIM_F = 3072
_DIM_T = 256
_CHUNK_SIZE = _HOP * (_DIM_T - 1)
_MARGIN = _HOP * 16  # 16,384 samples (~0.37 s) overlap margin on each side
_COMPENSATE = 1.009


def _resample_linear(x: np.ndarray, src_rate: int, dst_rate: int, dst_len: int = 0) -> np.ndarray:
    """Linearly resamples a 1-D float32 signal between sample rates."""
    if len(x) == 0:
        return x
    n_out = dst_len if dst_len > 0 else max(1, round(len(x) * dst_rate / src_rate))
    if n_out == len(x):
        return x.astype(np.float32, copy=False)
    xp = np.linspace(0.0, float(len(x) - 1), num=len(x), dtype=np.float64)
    x_new = np.linspace(0.0, float(len(x) - 1), num=n_out, dtype=np.float64)
    return np.interp(x_new, xp, x).astype(np.float32)


def _stft_mdx(chunk: np.ndarray, window: np.ndarray) -> np.ndarray:
    """Computes the MDX-Net (1, 4, _DIM_F, _DIM_T) float32 spectrogram of a
    (2, _CHUNK_SIZE) stereo float32 chunk."""
    pad = _N_FFT // 2
    padded = np.pad(chunk, ((0, 0), (pad, pad)), mode="reflect")
    # Frame indices: 0, _HOP, 2*_HOP, ..., (_DIM_T - 1)*_HOP.
    starts = np.arange(_DIM_T) * _HOP
    idx = starts[:, None] + np.arange(_N_FFT)[None, :]
    frames_l = padded[0, idx] * window[None, :]
    frames_r = padded[1, idx] * window[None, :]
    spec_l = cast(
        np.ndarray[Any, Any], np.fft.rfft(frames_l, n=_N_FFT, axis=1)[:, :_DIM_F].T
    )  # (_DIM_F, _DIM_T)
    spec_r = cast(np.ndarray[Any, Any], np.fft.rfft(frames_r, n=_N_FFT, axis=1)[:, :_DIM_F].T)
    out = np.empty((1, 4, _DIM_F, _DIM_T), dtype=np.float32)
    out[0, 0] = np.real(spec_l)
    out[0, 1] = np.imag(spec_l)
    out[0, 2] = np.real(spec_r)
    out[0, 3] = np.imag(spec_r)
    return out


def _istft_mdx(spec: np.ndarray, window: np.ndarray) -> np.ndarray:
    """Inverts a (1, 4, _DIM_F, _DIM_T) float32 MDX-Net spectrogram back into
    a (2, _CHUNK_SIZE) stereo float32 waveform."""
    n_bins = _N_FFT // 2 + 1
    full_l = np.zeros((_DIM_T, n_bins), dtype=np.complex64)
    full_r = np.zeros((_DIM_T, n_bins), dtype=np.complex64)
    full_l[:, :_DIM_F] = (spec[0, 0] + 1j * spec[0, 1]).T
    full_r[:, :_DIM_F] = (spec[0, 2] + 1j * spec[0, 3]).T
    frames_l = np.fft.irfft(full_l, n=_N_FFT, axis=1).astype(np.float32) * window[None, :]
    frames_r = np.fft.irfft(full_r, n=_N_FFT, axis=1).astype(np.float32) * window[None, :]

    pad = _N_FFT // 2
    total = _CHUNK_SIZE + 2 * pad
    out = np.zeros((2, total), dtype=np.float32)
    win_sq = np.zeros(total, dtype=np.float32)
    w2 = window * window
    for t in range(_DIM_T):
        s = t * _HOP
        e = s + _N_FFT
        out[0, s:e] += frames_l[t]
        out[1, s:e] += frames_r[t]
        win_sq[s:e] += w2
    mask = win_sq > 1e-8
    out[0, mask] /= win_sq[mask]
    out[1, mask] /= win_sq[mask]
    return out[:, pad : pad + _CHUNK_SIZE]


class VocalSeparator:
    """MDX-Net vocal separator running on ONNX Runtime (CoreML MLProgram on
    macOS, CUDA when available, else CPU), loaded on first use and released
    after idle."""

    def __init__(self, folder: Path, model: str = VOCAL_MODEL_FILE):
        self._model = folder / model
        self._session: Any = None
        self._lock = threading.Lock()
        self._window = np.hanning(_N_FFT + 1)[:-1].astype(np.float32)

    def ready(self) -> bool:
        return self._model.is_file()

    def release(self) -> None:
        with self._lock:
            self._session = None

    def _load(self) -> Any:
        if self._session is None:
            import onnxruntime  # pyright: ignore[reportMissingTypeStubs]

            ort: Any = onnxruntime
            opts: Any = ort.SessionOptions()
            opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL
            available: set[str] = set(ort.get_available_providers())
            providers: list[Any]
            if "CoreMLExecutionProvider" in available:
                providers = [
                    (
                        "CoreMLExecutionProvider",
                        {
                            "ModelFormat": "MLProgram",
                            "MLComputeUnits": "ALL",
                            "EnableOnSubgraphs": "1",
                        },
                    ),
                    "CPUExecutionProvider",
                ]
            elif "CUDAExecutionProvider" in available:
                providers = ["CUDAExecutionProvider", "CPUExecutionProvider"]
            else:
                providers = ["CPUExecutionProvider"]
            try:
                self._session = ort.InferenceSession(
                    str(self._model), sess_options=opts, providers=providers
                )
            except Exception:
                self._session = ort.InferenceSession(
                    str(self._model), sess_options=opts, providers=["CPUExecutionProvider"]
                )
        return self._session

    def separate(self, pcm: bytes) -> bytes:
        """Extracts vocals from 16 kHz mono 16-bit little-endian PCM,
        returning 16 kHz mono 16-bit PCM of the exact same length."""
        if not pcm:
            return pcm
        n_samples = len(pcm) // 2
        if n_samples == 0:
            return pcm
        mono16 = np.frombuffer(pcm, dtype=np.int16).astype(np.float32) / 32768.0
        mono44 = _resample_linear(mono16, _IN_RATE, _MODEL_RATE)
        stereo = np.stack([mono44, mono44], axis=0)
        vocals = self._separate_stereo(stereo)
        vocals_mono44 = 0.5 * (vocals[0] + vocals[1])
        vocals_mono16 = _resample_linear(vocals_mono44, _MODEL_RATE, _IN_RATE, dst_len=n_samples)
        clipped = np.clip(vocals_mono16 * 32768.0, -32768.0, 32767.0).astype(np.int16)
        return clipped.tobytes()

    def _separate_stereo(self, stereo: np.ndarray) -> np.ndarray:
        """Runs chunked overlap-trimmed MDX-Net inference over a (2, N)
        44.1 kHz stereo float32 array."""
        length = stereo.shape[1]
        step = _CHUNK_SIZE - 2 * _MARGIN
        out = np.zeros_like(stereo, dtype=np.float32)
        with self._lock:
            session = self._load()
            input_name = session.get_inputs()[0].name
            for pos in range(0, length, step):
                # Read [_MARGIN before pos .. pos + step + _MARGIN], zero-padded at edges.
                src_start = pos - _MARGIN
                src_end = src_start + _CHUNK_SIZE
                chunk = np.zeros((2, _CHUNK_SIZE), dtype=np.float32)
                valid_l = max(0, src_start)
                valid_r = min(length, src_end)
                dst_l = valid_l - src_start
                dst_r = dst_l + (valid_r - valid_l)
                if valid_r > valid_l:
                    chunk[:, dst_l:dst_r] = stereo[:, valid_l:valid_r]
                if float(np.max(np.abs(chunk))) < 1e-4:
                    continue

                spec = _stft_mdx(chunk, self._window)
                pred = cast(list[np.ndarray], session.run(None, {input_name: spec}))[0]
                sep = _istft_mdx(pred * _COMPENSATE, self._window)

                take = min(step, length - pos)
                out[:, pos : pos + take] = sep[:, _MARGIN : _MARGIN + take]
        return out
