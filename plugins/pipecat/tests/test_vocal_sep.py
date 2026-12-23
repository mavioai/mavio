"""Tests for MDX-Net ONNX vocal separation STFT/ISTFT and chunked pipeline."""

from pathlib import Path
from typing import Any

import numpy as np

from mavio_pipecat.vocal_sep import VocalSeparator


class _IdentityInput:
    name = "input"


class _IdentitySession:
    """Mock ONNX Runtime session returning the input spectrogram unchanged."""

    def get_inputs(self) -> list[_IdentityInput]:
        return [_IdentityInput()]

    def run(self, _outputs: Any, feeds: dict[str, np.ndarray]) -> list[np.ndarray]:
        return [feeds["input"]]


def test_vocal_separator_roundtrip_preserves_length_and_signal(tmp_path: Path) -> None:
    sep = VocalSeparator(tmp_path)
    sep._session = _IdentitySession()  # pyright: ignore[reportPrivateUsage]

    # 2 seconds of a 440 Hz sine wave at 16 kHz mono 16-bit PCM.
    t = np.arange(32000, dtype=np.float32) / 16000.0
    wave = (np.sin(2.0 * np.pi * 440.0 * t) * 16000.0).astype(np.int16)
    pcm = wave.tobytes()

    out = sep.separate(pcm)
    assert len(out) == len(pcm)

    recovered = np.frombuffer(out, dtype=np.int16).astype(np.float32)
    orig = wave.astype(np.float32)
    # Trim tiny edge transients and check high correlation (> 0.99).
    corr = float(np.corrcoef(orig[1000:-1000], recovered[1000:-1000])[0, 1])
    assert corr > 0.99


def test_vocal_separator_empty_pcm(tmp_path: Path) -> None:
    sep = VocalSeparator(tmp_path)
    assert sep.separate(b"") == b""
