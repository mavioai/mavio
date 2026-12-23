"""Native Apple Silicon (Metal / MLX) Whisper transcription on macOS arm64.

Runs in-process inside the pipecat plugin when Mavio runs natively on an
Apple Silicon Mac, avoiding Docker / speaches CPU overhead while sharing
the plugin's download-models task, MMS forced aligner, and voice-session lock.
"""

import platform
import sys
import types
from pathlib import Path
from typing import Any, cast

import numpy as np

# Service ID in the transcription catalog (no container dependency).
MLX_SERVICE = "mlx-whisper"

# Curated MLX Whisper models on Hugging Face.
MLX_MODELS: tuple[tuple[str, str], ...] = (
    ("mlx-community/whisper-large-v3-turbo", "large-v3-turbo (1.6 GB)"),
    ("mlx-community/whisper-large-v3-mlx", "large-v3 (3 GB)"),
    ("mlx-community/whisper-medium-mlx", "medium (1.5 GB)"),
    ("mlx-community/whisper-small-mlx", "small (480 MB)"),
    ("mlx-community/whisper-base-mlx", "base (145 MB)"),
    ("mlx-community/whisper-tiny-mlx", "tiny (75 MB)"),
)

MLX_QUALITY: dict[str, int] = {
    "mlx-community/whisper-tiny-mlx": 1,
    "mlx-community/whisper-base-mlx": 2,
    "mlx-community/whisper-small-mlx": 3,
    "mlx-community/whisper-medium-mlx": 4,
    "mlx-community/whisper-large-v3-turbo": 5,
    "mlx-community/whisper-large-v3-mlx": 6,
}

_READY_MARKER = ".ready"
_RATE = 16000
_VAD_WINDOW = 512  # 32 ms at 16 kHz, required by Silero VAD v5
_VAD_THRESHOLD = 0.30
_VAD_NEG_THRESHOLD = 0.18
# Energy fallback on vocal-separated audio: catches whispered/breathy speech
# that Silero VAD scores near 0 while ignoring pure BGM (whose separated RMS
# sits around 0.003-0.004).
_VOCAL_RMS_THRESHOLD = 0.015
_VOCAL_RMS_NEG = 0.008
_VAD_MIN_SILENCE_S = 0.40
_VAD_PAD_S = 0.30
_VAD_MAX_CHUNK_S = 28.0
_VAD_MERGE_GAP_S = 1.5
_VAD_MIN_AUDIO_S = 30.0  # skip VAD on short clips (e.g. 30 s language detection)

_vad_model: Any = None


def _get_vad_model() -> Any:
    """Loads pipecat's bundled Silero VAD ONNX model once (CPU, <1 s per 10 min)."""
    global _vad_model
    if _vad_model is not None:
        return _vad_model
    import pipecat.audio.vad.silero as silero_mod

    onnx_path = Path(silero_mod.__file__).parent / "data" / "silero_vad.onnx"
    if not onnx_path.is_file():
        return None
    _vad_model = silero_mod.SileroOnnxModel(str(onnx_path), force_onnx_cpu=True)
    return _vad_model


def _vad_spans(
    audio: np.ndarray, vad_audio: np.ndarray | None = None
) -> list[tuple[int, int]] | None:
    """Returns merged speech sample ranges [(start, end), ...] using Silero VAD,
    or None if the local VAD model is unavailable.

    When vad_audio (vocal-separated audio) is supplied, takes the frame-wise
    maximum of Silero VAD on raw audio and vocal-separated audio (so BGM-masked
    speech is recovered without losing quiet non-BGM speech), plus a vocal-RMS
    fallback that catches whispered/breathy dialogue Silero VAD misses.
    """
    vad = _get_vad_model()
    if vad is None:
        return None
    n = len(audio)
    min_silence_frames = max(1, int(_VAD_MIN_SILENCE_S * _RATE / _VAD_WINDOW))
    pad_samples = int(_VAD_PAD_S * _RATE)
    max_chunk_samples = int(_VAD_MAX_CHUNK_S * _RATE)
    merge_gap_samples = int(_VAD_MERGE_GAP_S * _RATE)

    positions = range(0, n - _VAD_WINDOW + 1, _VAD_WINDOW)
    vad.reset_states()
    raw_probs = [float(vad(audio[pos : pos + _VAD_WINDOW], _RATE).item()) for pos in positions]
    has_sep = vad_audio is not None and vad_audio is not audio and len(vad_audio) == n
    if has_sep:
        assert vad_audio is not None
        vad.reset_states()
        sep_probs = [
            float(vad(vad_audio[pos : pos + _VAD_WINDOW], _RATE).item()) for pos in positions
        ]
    else:
        sep_probs = None

    raw: list[tuple[int, int]] = []
    speaking = False
    start_sample = 0
    silent_frames = 0

    for idx, pos in enumerate(positions):
        prob = raw_probs[idx]
        if sep_probs is not None and sep_probs[idx] > prob:
            prob = sep_probs[idx]
        vocal_rms = 0.0
        if has_sep:
            assert vad_audio is not None
            frame = vad_audio[pos : pos + _VAD_WINDOW]
            vocal_rms = float(np.sqrt(np.mean(frame * frame)))

        active = prob >= _VAD_THRESHOLD or vocal_rms >= _VOCAL_RMS_THRESHOLD
        quiet = prob < _VAD_NEG_THRESHOLD and vocal_rms < _VOCAL_RMS_NEG
        if not speaking:
            if active:
                speaking = True
                start_sample = pos
                silent_frames = 0
        else:
            if quiet:
                silent_frames += 1
                if silent_frames >= min_silence_frames:
                    end_sample = pos - (silent_frames - 1) * _VAD_WINDOW
                    raw.append(
                        (max(0, start_sample - pad_samples), min(n, end_sample + pad_samples))
                    )
                    speaking = False
                    silent_frames = 0
            else:
                silent_frames = 0

    if speaking:
        raw.append((max(0, start_sample - pad_samples), n))

    if not raw:
        return []

    # Split any overly long span, then pack adjacent spans within merge_gap_samples.
    pieces: list[tuple[int, int]] = []
    for a, b in raw:
        while b - a > max_chunk_samples:
            pieces.append((a, a + max_chunk_samples))
            a += max_chunk_samples
        if b > a:
            pieces.append((a, b))

    merged: list[tuple[int, int]] = [pieces[0]]
    for a, b in pieces[1:]:
        pa, pb = merged[-1]
        if a - pb <= merge_gap_samples and b - pa <= max_chunk_samples:
            merged[-1] = (pa, max(pb, b))
        else:
            merged.append((a, b))
    return merged


def is_supported() -> bool:
    """Whether native Apple Silicon MLX Whisper is available on this host."""
    return sys.platform == "darwin" and platform.machine() == "arm64"


def model_ready(folder: Path) -> bool:
    """Whether an MLX Whisper model folder has finished downloading."""
    return (folder / _READY_MARKER).is_file() and (folder / "config.json").is_file()


def download_model(repo_id: str, dest: Path) -> None:
    """Downloads an MLX Whisper model repository from Hugging Face into dest."""
    import huggingface_hub  # pyright: ignore[reportMissingTypeStubs]

    dest.mkdir(parents=True, exist_ok=True)
    cast(Any, huggingface_hub).snapshot_download(repo_id=repo_id, local_dir=str(dest))
    (dest / _READY_MARKER).write_text(repo_id)


def _import_mlx_whisper() -> Any:
    """Imports mlx_whisper, stubbing numba.jit when numba is excluded from
    the workspace (numba is only used by word_timestamps DTW, which we do
    not call because MMS forced alignment times every word)."""
    if "numba" not in sys.modules:
        try:
            import numba  # type: ignore[import-not-found] # noqa: F401
        except ImportError:
            stub = types.ModuleType("numba")
            stub.jit = lambda *_a, **_kw: lambda f: f  # type: ignore[attr-defined]
            sys.modules["numba"] = stub
    import mlx_whisper  # type: ignore[import-not-found]

    return mlx_whisper


def transcribe_pcm(
    model_path: Path,
    pcm: bytes,
    language: str | None,
    translate: bool,
    prompt: str = "",
    *,
    vad_pcm: bytes | None = None,
) -> tuple[str, list[dict[str, Any]]]:
    """Transcribes 16 kHz mono 16-bit little-endian PCM using MLX Whisper on
    Apple Silicon Metal, returning (detected_language, segments).

    For chunks longer than 30 s, runs pipecat's bundled Silero VAD locally
    first so Whisper only decodes actual speech spans instead of burning
    multi-temperature fallback passes over long silence or BGM stretches.
    When vad_pcm is provided (e.g. vocal-separated audio), VAD runs on
    vad_pcm while Whisper still decodes the full-bandwidth original pcm.
    """
    if not pcm:
        return "", []
    mlx_whisper = _import_mlx_whisper()
    audio = np.frombuffer(pcm, dtype=np.int16).astype(np.float32) / 32768.0
    vad_audio = (
        np.frombuffer(vad_pcm, dtype=np.int16).astype(np.float32) / 32768.0
        if vad_pcm is not None and len(vad_pcm) == len(pcm)
        else None
    )
    kwargs: dict[str, Any] = {
        "path_or_hf_repo": str(model_path),
        "task": "translate" if translate else "transcribe",
        "condition_on_previous_text": False,
        "no_speech_threshold": 0.8,
        "logprob_threshold": -2.0,
        "temperature": (0.0, 0.2),
    }
    if language and not translate:
        kwargs["language"] = language
    if prompt:
        kwargs["initial_prompt"] = prompt

    if len(audio) > int(_VAD_MIN_AUDIO_S * _RATE):
        spans = _vad_spans(audio, vad_audio)
        if spans is not None:
            if not spans:
                return language or "", []
            detected = ""
            out: list[dict[str, Any]] = []
            for s_idx, e_idx in spans:
                clip = audio[s_idx:e_idx]
                clip_dur = len(clip) / _RATE
                offset_s = s_idx / _RATE
                res = cast(dict[str, Any], mlx_whisper.transcribe(clip, **kwargs))
                detected = detected or str(res.get("language", ""))
                for raw_seg in cast(list[dict[str, Any]], res.get("segments") or []):
                    seg = dict(raw_seg)
                    seg_start = max(0.0, min(float(seg.get("start", 0.0)), clip_dur))
                    seg_end = max(seg_start, min(float(seg.get("end", clip_dur)), clip_dur))
                    seg["start"] = offset_s + seg_start
                    seg["end"] = offset_s + seg_end
                    out.append(seg)
            return detected or (language or ""), out

    result = cast(dict[str, Any], mlx_whisper.transcribe(audio, **kwargs))
    detected = str(result.get("language", ""))
    segments = cast(list[dict[str, Any]], result.get("segments") or [])
    return detected, segments
