"""The local models of the bundled services (docs/plugins.md §8.16):
Whisper's in the volume of its container, speaches, which downloads them
from Hugging Face, and Kokoro's and Piper's in the plugin's data
folder, from their releases, with g2pW's for Piper's voices spelled in
pinyin, and MMS's forced aligner, which times transcriptions by their
words, from Hugging Face. They are downloaded by the plugin's download-models task,
Kokoro's through the proxy the administrator gives the plugin, which the
environment's HTTPS_PROXY names; an engine whose model is missing is not
ready."""

import asyncio
import tarfile
import threading
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from pathlib import Path
from typing import TYPE_CHECKING

import httpx
from loguru import logger

from mavio_pipecat.align import MODEL_FILE, REPOSITORY, VOCAB_FILE, Aligner
from mavio_pipecat.mlx_whisper_engine import (
    download_model as download_mlx_model,
)
from mavio_pipecat.mlx_whisper_engine import (
    model_ready as mlx_model_ready,
)
from mavio_pipecat.speaches import Speaches
from mavio_pipecat.vocal_sep import VOCAL_MODEL_FILE, VOCAL_MODEL_URL, VocalSeparator

if TYPE_CHECKING:
    from piper.phonemize_chinese import ChinesePhonemizer

# Progress is told the fraction of a download done, 0 to 1, and what it
# downloads, such as "kokoro · kokoro-v1.0.onnx · 93/310 MB".
type Progress = Callable[[float, str], Awaitable[None]]

_KOKORO_RELEASE = "https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.0/"
_KOKORO_FILES = ("kokoro-v1.0.onnx", "voices-v1.0.bin")
_PIPER_VOICES = "https://huggingface.co/rhasspy/piper-voices/resolve/main/"
# g2pW, which gives Chinese text's pinyin, as Piper's Chinese phonemizer
# downloads it, and the tokenizer of bert-base-chinese it runs on, which
# transformers would otherwise fetch on first use.
_G2PW_ARCHIVE = (
    "https://huggingface.co/datasets/rhasspy/piper-checkpoints/resolve/main/"
    "zh/zh_CN/_resources/g2pw.tar.gz"
)
_BERT_CHINESE = "https://huggingface.co/google-bert/bert-base-chinese/resolve/main/"
_BERT_FILES = ("vocab.txt", "tokenizer_config.json", "config.json")


@dataclass(frozen=True)
class ModelRef:
    """A local model: Whisper's of an ID, Kokoro's, or Piper's of a voice."""

    kind: str
    name: str = ""

    def __str__(self) -> str:
        return f"{self.kind} {self.name}".strip()


def whisper_model(name: str) -> ModelRef:
    return ModelRef("whisper", name)


def mlx_whisper_model(name: str) -> ModelRef:
    return ModelRef("mlx-whisper", name)


def kokoro_model() -> ModelRef:
    return ModelRef("kokoro")


def piper_model(voice: str) -> ModelRef:
    return ModelRef("piper", voice)


# g2pW's model and its tokenizer, for Piper's voices spelled in pinyin.
G2PW = ModelRef("g2pw")
# MMS's forced aligner, timing transcriptions by their words.
ALIGNER = ModelRef("aligner")
# MDX-Net vocal separator, downloaded on demand when vocal separation is enabled.
VOCAL_SEPARATOR = ModelRef("vocal-separator")


def piper_voice_url(voice: str) -> str:
    """The base URL of a Piper voice's files, by its name, such as
    "en_US-lessac-medium": its language, name and quality."""
    parts = voice.split("-")
    if len(parts) < 3 or "_" not in parts[0] or any(not p for p in parts):
        raise ValueError(f"not a Piper voice: {voice!r}")
    lang, name, quality = parts[0], "-".join(parts[1:-1]), parts[-1]
    return f"{_PIPER_VOICES}{lang.split('_')[0]}/{lang}/{name}/{quality}/{voice}"


@dataclass(frozen=True)
class KokoroFiles:
    model: Path
    voices: Path


class Models:
    """The models in a folder and in speaches, shared by every session."""

    def __init__(self, root: Path, speaches: Speaches | None = None):
        self.root = root
        self.speaches = speaches or Speaches()
        self._downloading: dict[ModelRef, asyncio.Task[None]] = {}
        self._chinese: ChinesePhonemizer | None = None
        self._chinese_lock = threading.Lock()
        self.aligner = Aligner(root / "aligner", Path(MODEL_FILE).name, VOCAB_FILE)
        self.vocal_separator = VocalSeparator(root / "vocal-separator", VOCAL_MODEL_FILE)

    def ready(self, ref: ModelRef | None) -> bool:
        """Whether a model is downloaded, blocking; no model is. One
        downloading is not, though speaches lists a Whisper model as soon as
        its download starts."""
        if ref is None:
            return True
        if ref in self._downloading:
            return False
        match ref.kind:
            case "whisper":
                return self.speaches.has(ref.name)
            case "mlx-whisper":
                return mlx_model_ready(self.mlx_whisper(ref.name))
            case "kokoro":
                files = self.kokoro()
                return files.model.is_file() and files.voices.is_file()
            case "piper":
                model = self.piper(ref.name)
                return model.is_file() and model.with_suffix(".onnx.json").is_file()
            case "g2pw":
                g2pw, bert = self.g2pw()
                return (g2pw / "g2pw.onnx").is_file() and all(
                    (bert / f).is_file() for f in _BERT_FILES
                )
            case "aligner":
                return self.aligner.ready()
            case "vocal-separator":
                return self.vocal_separator.ready()
            case _:
                return False

    def mlx_whisper(self, repo_id: str) -> Path:
        """The local folder holding an MLX Whisper model."""
        return self.root / "mlx-whisper" / repo_id.replace("/", "--")

    def kokoro(self) -> KokoroFiles:
        folder = self.root / "kokoro"
        return KokoroFiles(folder / _KOKORO_FILES[0], folder / _KOKORO_FILES[1])

    def piper(self, voice: str) -> Path:
        """The model of a Piper voice, its configuration beside it."""
        return self.root / "piper" / (voice + ".onnx")

    def g2pw(self) -> tuple[Path, Path]:
        """g2pW's folder and its tokenizer's."""
        folder = self.root / "piper"
        return folder / "g2pW", folder / "bert-base-chinese"

    def chinese(self) -> ChinesePhonemizer:
        """Piper's Chinese phonemizer on the downloaded g2pW, loaded once,
        in seconds, and shared by every session; blocking."""
        with self._chinese_lock:
            if self._chinese is None:
                from piper.g2pw_onnx import G2PWOnnxConverter
                from piper.phonemize_chinese import ChinesePhonemizer
                from unicode_rbnf import RbnfEngine

                g2pw, bert = self.g2pw()
                # Its own constructor downloads g2pW, and transformers the
                # tokenizer, both downloaded here already.
                phonemizer = ChinesePhonemizer.__new__(ChinesePhonemizer)
                phonemizer.g2p = G2PWOnnxConverter(
                    model_dir=g2pw,
                    style="pinyin",
                    model_source=str(bert),
                    enable_non_tradional_chinese=True,
                )
                phonemizer.number_engine = RbnfEngine.for_language("zh")
                self._chinese = phonemizer
            return self._chinese

    async def download(self, refs: list[ModelRef], progress: Progress | None = None) -> list[str]:
        """Downloads the models missing, one at a time, returning those it
        downloaded; a download already running is waited for. One failing
        leaves the others downloaded, and fails after them.

        progress is told the fraction done, 0 to 1, by the models done and
        the bytes of the one downloading where its size is known (Kokoro's
        and Piper's; speaches tells none of a Whisper model), and the model
        and file downloading."""
        done: list[str] = []
        failed: list[Exception] = []
        todo = [ref for ref in dict.fromkeys(refs) if not await asyncio.to_thread(self.ready, ref)]
        report = progress or _ignore
        for i, ref in enumerate(todo):
            await report(i / len(todo), str(ref))

            async def part(f: float, status: str, i: int = i, ref: ModelRef = ref) -> None:
                await report((i + f) / len(todo), f"{ref} · {status}" if status else str(ref))

            task = self._downloading.get(ref)
            if task is None:
                task = asyncio.create_task(self._download(ref, part))
                self._downloading[ref] = task
                task.add_done_callback(lambda _t, ref=ref: self._downloading.pop(ref, None))
            try:
                await asyncio.shield(task)
            except Exception as e:
                logger.warning(f"downloading the {ref} model failed: {e!r}")
                failed.append(e)
                continue
            done.append(str(ref))
        if failed:
            raise ExceptionGroup("downloading the models", failed)
        return done

    async def _download(self, ref: ModelRef, progress: Progress) -> None:
        logger.info(f"downloading the {ref} model")
        match ref.kind:
            case "whisper":
                await self.speaches.download(ref.name)
            case "mlx-whisper":
                await asyncio.to_thread(download_mlx_model, ref.name, self.mlx_whisper(ref.name))
            case "kokoro":
                n = len(_KOKORO_FILES)
                for i, name in enumerate(_KOKORO_FILES):

                    async def part(f: float, status: str, i: int = i) -> None:
                        await progress((i + f) / n, status)

                    await _fetch(_KOKORO_RELEASE + name, self.root / "kokoro" / name, part)
            case "piper":
                url, model = piper_voice_url(ref.name), self.piper(ref.name)
                # The configuration is small; the model, tens of MB, tells
                # the progress.
                await _fetch(url + ".onnx.json", model.with_suffix(".onnx.json"))
                await _fetch(url + ".onnx", model, progress)
            case "g2pw":
                g2pw, bert = self.g2pw()
                for name in _BERT_FILES:
                    await _fetch(_BERT_CHINESE + name, bert / name)
                if not await asyncio.to_thread((g2pw / "g2pw.onnx").is_file):
                    archive = g2pw.with_name("g2pw.tar.gz")
                    await _fetch(_G2PW_ARCHIVE, archive, progress)
                    await asyncio.to_thread(_unpack, archive, g2pw)
            case "aligner":
                # The vocabulary is small; the model, 317 MB, tells the
                # progress.
                folder = self.root / "aligner"
                await _fetch(REPOSITORY + VOCAB_FILE, folder / VOCAB_FILE)
                await _fetch(REPOSITORY + MODEL_FILE, folder / Path(MODEL_FILE).name, progress)
            case "vocal-separator":
                folder = self.root / "vocal-separator"
                await _fetch(VOCAL_MODEL_URL, folder / VOCAL_MODEL_FILE, progress)
            case _:
                raise ValueError(f"unknown model {ref}")
        logger.info(f"downloaded the {ref} model")


async def _ignore(_: float, __: str) -> None:
    pass


def _unpack(archive: Path, dest: Path) -> None:
    """Unpacks an archive's files into a folder whole, then removes it."""
    part = dest.with_name(dest.name + ".part")
    with tarfile.open(archive) as tar:
        tar.extractall(part, filter="data")
    part.rename(dest)
    archive.unlink()


async def _fetch(url: str, dest: Path, progress: Progress = _ignore) -> None:
    """Downloads a file whole or not at all, logging and reporting its
    progress by the tenth, with the file's name and the MB downloaded."""
    if await asyncio.to_thread(dest.is_file):
        return
    await asyncio.to_thread(dest.parent.mkdir, parents=True, exist_ok=True)
    part = dest.with_name(dest.name + ".part")
    async with (
        httpx.AsyncClient(follow_redirects=True, timeout=httpx.Timeout(30, read=300)) as http,
        http.stream("GET", url) as r,
    ):
        r.raise_for_status()
        size = int(r.headers.get("content-length", 0))
        got, logged = 0, 0
        with part.open("wb") as f:
            async for chunk in r.aiter_bytes(1 << 20):
                f.write(chunk)
                got += len(chunk)
                if size and got * 10 // size > logged:
                    logged = got * 10 // size
                    logger.info(f"{dest.name}: {logged * 10}% of {size >> 20} MB")
                    await progress(logged / 10, f"{dest.name} · {got >> 20}/{size >> 20} MB")
    await asyncio.to_thread(part.rename, dest)
