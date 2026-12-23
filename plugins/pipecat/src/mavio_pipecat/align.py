"""Forced alignment of transcribed text to its speech, as WhisperX does it:
a CTC model of speech, MMS's forced aligner of 1,130 languages, tells
the probability of each letter in each 20 milliseconds of the audio, and
the most likely path through them of a segment's text, romanized, tells
when each of its words is said. A segment is then timed by its words
rather than by Whisper's own timestamps, which stretch over the breathing
and sounds around what is said, and is split into sentences where they
end or where a long pause parts its words.

Japanese is romanized by its readings (pykakasi), Chinese by its pinyin
(pypinyin), Cantonese by its Jyutping (ToJyutping), every other language
by anyascii; what romanizes to no letter of the model, such as digits, is
timed by its neighbours. Thai, Lao, Khmer and Burmese, written without
spaces between words, are aligned a letter with its marks at a time, and
their sentences parted only at the spaces between phrases."""

import itertools
import json
import math
import threading
import unicodedata
from collections.abc import Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Any, cast

import numpy as np

# The audio's rate.
RATE = 16000
# How far around a segment's times its words are looked for.
_PAD = 0.2
# Segments longer than this are left as they are: no service gives them
# with speech in them throughout.
_LONGEST = 120.0
# The shortest audio the model takes, in seconds: a frame and a little.
_SHORTEST = 0.05
# The least confidence of a segment's path (ctc_path) for its text to be
# taken as what is said: the mean best-frame log-probability gap per
# aligned token (0 when each token is the frame's likeliest letter).
# Measuring only the aligned token frames keeps real short, padded or
# partial utterances in noisy audio while still dropping text Whisper
# made up over silence or breathing.
_LEAST_CONFIDENCE = -4.0
# A pause between words at least this long ends a sentence.
_PAUSE = 1.0
# Marks ending a sentence: the ideographic full stop, the fullwidth
# exclamation and question marks, theirs and the ellipsis.
_ENDS = frozenset("\u3002\uff01\uff1f!?\u2026")
_NEG = np.float32(-1e30)


@dataclass(frozen=True)
class TimedWord:
    """A single aligned word or character unit with its times in seconds."""

    start: float
    end: float
    text: str


@dataclass(frozen=True)
class Timed:
    """Something said, with its times in seconds and optional word times."""

    start: float
    end: float
    text: str
    words: tuple[TimedWord, ...] = ()


@dataclass
class _Unit:
    """A word of a segment's text, or a mora of one, the letters of the
    model it reads as, whether it goes on the word before it, where it is
    in the text, and when it is said once aligned."""

    text: str
    letters: list[int]
    joined: bool = False
    at: int = 0
    start: float | None = None
    end: float | None = None


def _base(language: str) -> str:
    return language.lower().replace("_", "-").split("-")[0]


def _plain(text: str) -> str:
    """text without accents, lowercase."""
    return "".join(
        c for c in unicodedata.normalize("NFKD", text.lower()) if not unicodedata.combining(c)
    )


# Kana written small or lengthening a vowel, belonging to the mora before.
_ATTACHED = frozenset(
    "\u3041\u3043\u3045\u3047\u3049\u3083\u3085\u3087\u308e"
    "\u30a1\u30a3\u30a5\u30a7\u30a9\u30e3\u30e5\u30e7\u30ee\u30fc"
)


# The honorific prefixes written in kana.
_PREFIXES = frozenset(("\u3054", "\u304a"))


# Languages written without spaces between their words, where a space
# parts phrases.
_UNSPACED = frozenset(("th", "lo", "km", "my"))


def _clusters(word: str) -> list[str]:
    """word split into letters, each with the marks written on it."""
    out: list[str] = []
    for c in word:
        if out and unicodedata.category(c) in ("Mn", "Mc", "Me"):
            out[-1] += c
        else:
            out.append(c)
    return out


def _is_kana(c: str) -> bool:
    return "\u3041" <= c <= "\u30ff"


def _morae(kana: str) -> list[str]:
    """kana split into morae, a small kana or a long vowel mark with the
    kana before it."""
    out: list[str] = []
    for c in kana:
        if out and c in _ATTACHED:
            out[-1] += c
        else:
            out.append(c)
    return out


class Romanizer:
    """Romanizes text a language's way, into words of letters."""

    def __init__(self) -> None:
        self._kakasi: Any = None
        self._lock = threading.Lock()

    def units(self, text: str, language: str, vocab: dict[str, int]) -> list[_Unit]:
        def letters(roman: str) -> list[int]:
            return [vocab[c] for c in _plain(roman) if c in vocab]

        match _base(language):
            case "ja":
                with self._lock:
                    if self._kakasi is None:
                        import pykakasi

                        self._kakasi = pykakasi.kakasi()
                    out: list[_Unit] = []
                    for c in self._kakasi.convert(text):
                        if not c["orig"]:
                            continue
                        if not all(_is_kana(k) for k in c["orig"]):
                            # Kanji after the honorific prefix ご or お
                            # are a word with it, as ご飯.
                            prefixed = bool(out) and out[-1].text in _PREFIXES
                            out.append(_Unit(c["orig"], letters(c["hepburn"]), joined=prefixed))
                            continue
                        # Kana a mora at a time, so that a pause inside
                        # a run of them is seen.
                        for i, m in enumerate(_morae(c["orig"])):
                            roman = "".join(r["hepburn"] for r in self._kakasi.convert(m))
                            out.append(_Unit(m, letters(roman), joined=i > 0))
                return out
            case "yue":
                import ToJyutping  # pyright: ignore[reportMissingTypeStubs]
                from anyascii import anyascii

                pairs = cast(
                    list[tuple[str, str | None]],
                    ToJyutping.get_jyutping_list("".join(text.split())),  # pyright: ignore[reportUnknownMemberType]
                )
                return [_Unit(c, letters(r or anyascii(c))) for c, r in pairs]
            case base if base in _UNSPACED:
                from anyascii import anyascii

                return [
                    _Unit(c, letters(anyascii(c)), joined=i > 0)
                    for w in text.split()
                    for i, c in enumerate(_clusters(w))
                ]
            case "zh":
                from anyascii import anyascii
                from pypinyin import lazy_pinyin

                chars = [c for c in text if not c.isspace()]
                # Each character read on its own, anything but Chinese
                # as it is.
                readings = lazy_pinyin(chars)
                if len(readings) != len(chars):
                    readings = [anyascii(c) for c in chars]
                return [_Unit(c, letters(r)) for c, r in zip(chars, readings, strict=True)]
            case _:
                from anyascii import anyascii

                return [_Unit(w, letters(anyascii(w))) for w in text.split()]


def ctc_path(emission: np.ndarray, tokens: Sequence[int]) -> tuple[list[int], list[int], float]:
    """The most likely CTC path of tokens through emission, the log
    probabilities of each frame's letters with the blank first: the frames
    each token starts and ends at, and the path's confidence, how much
    less likely it is than the likeliest letters of each frame taken
    freely, per token (0 when they are the tokens)."""
    frames, n = len(emission), len(tokens)
    states = 2 * n + 1
    ext = np.zeros(states, dtype=np.int64)
    ext[1::2] = tokens
    # A token may follow the token before it straight away, without a
    # blank between, unless it is the same.
    skip = np.zeros(states, dtype=bool)
    skip[3::2] = ext[3::2] != ext[1:-2:2]
    score = np.full(states, _NEG, dtype=np.float32)
    score[0] = emission[0, 0]
    score[1] = emission[0, ext[1]]
    back = np.zeros((frames, states), dtype=np.int8)
    for t in range(1, frames):
        stay = score
        step = np.concatenate(([_NEG], score[:-1]))
        jump = np.where(skip, np.concatenate(([_NEG, _NEG], score[:-2])), _NEG)
        moves = np.stack([stay, step, jump])
        b = moves.argmax(0)
        score = moves[b, np.arange(states)] + emission[t, ext]
        back[t] = b
    s = states - 1 if score[-1] >= score[-2] else states - 2
    first, last = [-1] * n, [-1] * n
    for t in range(frames - 1, -1, -1):
        if s % 2 == 1:
            i = s // 2
            first[i] = t
            if last[i] < 0:
                last[i] = t
        s -= int(back[t, s])
    frame_max = emission.max(1)
    confidence = (
        sum(
            float(
                (
                    emission[first[i] : last[i] + 1, tokens[i]] - frame_max[first[i] : last[i] + 1]
                ).max()
            )
            for i in range(n)
        )
        / n
    )
    return first, last, confidence


class Aligner:
    """MMS's forced aligner, an ONNX model and its vocabulary in a folder,
    loaded on first use and kept until released; blocking, for a worker
    thread."""

    def __init__(self, folder: Path, model: str, vocab: str):
        self._model = folder / model
        self._vocab = folder / vocab
        self._session: Any = None
        self._letters: dict[str, int] = {}
        self._romanizer = Romanizer()
        self._lock = threading.Lock()

    def ready(self) -> bool:
        return self._model.is_file() and self._vocab.is_file()

    def release(self) -> None:
        """Frees the model's memory until it is used again."""
        with self._lock:
            self._session = None

    def _load(self) -> Any:
        if self._session is None:
            import onnxruntime  # pyright: ignore[reportMissingTypeStubs]

            self._letters = {
                k: v for k, v in json.loads(self._vocab.read_text()).items() if len(k) == 1
            }
            self._session = onnxruntime.InferenceSession(
                str(self._model), providers=["CPUExecutionProvider"]
            )
        return self._session

    def _emission(self, session: Any, audio: np.ndarray) -> np.ndarray:
        x = (audio - audio.mean()) / math.sqrt(float(audio.var()) + 1e-7)
        logits = cast(
            list[np.ndarray],
            session.run(None, {session.get_inputs()[0].name: x[None, :].astype(np.float32)}),
        )
        z = np.asarray(logits[0][0], dtype=np.float32)
        z = z - z.max(-1, keepdims=True)
        return z - np.log(np.exp(z).sum(-1, keepdims=True))

    def align(self, pcm: bytes, segments: Sequence[Timed], language: str) -> list[Timed]:
        """segments, timed in seconds from the start of pcm, 16 kHz mono
        16-bit PCM, in a language, timed by their words and split into
        sentences; those that cannot be aligned are left as they are, and
        those whose text is not what is said (_LEAST_CONFIDENCE) left out.
        A segment's words are looked for no further than its neighbours'
        times, and no sentence starts before the one before it ends."""
        audio = np.frombuffer(pcm, dtype=np.int16).astype(np.float32) / 32768
        length = len(audio) / RATE
        out: list[Timed] = []
        with self._lock:
            session = self._load()
            for i, seg in enumerate(segments):
                lowest = segments[i - 1].end if i > 0 else 0.0
                highest = segments[i + 1].start if i + 1 < len(segments) else length
                from_ = max(seg.start - _PAD, min(lowest, seg.start), 0.0)
                to = min(seg.end + _PAD, max(highest, seg.end), length)
                for t in self._segment(session, audio, from_, to, seg, language):
                    start = max(t.start, out[-1].end) if out else t.start
                    end = max(t.end, start)
                    words = tuple(
                        TimedWord(
                            max(start, min(w.start, end)),
                            max(max(start, min(w.start, end)), min(w.end, end)),
                            w.text,
                        )
                        for w in t.words
                    )
                    out.append(Timed(start, end, t.text, words))
        return out

    def _segment(
        self,
        session: Any,
        audio: np.ndarray,
        from_: float,
        to: float,
        seg: Timed,
        language: str,
    ) -> list[Timed]:
        if to - from_ < _SHORTEST or to - from_ > _LONGEST:
            return [seg]
        units = self._romanizer.units(seg.text, language, self._letters)
        tokens = [k for u in units for k in u.letters]
        if not tokens:
            return [seg]
        emission = self._emission(session, audio[int(from_ * RATE) : int(to * RATE)])
        repeats = sum(1 for a, b in itertools.pairwise(tokens) if a == b)
        if len(emission) < len(tokens) + repeats:
            return [seg]
        first, last, confidence = ctc_path(emission, tokens)
        if confidence < _LEAST_CONFIDENCE:
            return []
        frame = (to - from_) / len(emission)
        i, cursor = 0, 0
        for u in units:
            found = seg.text.find(u.text, cursor)
            u.at = found if found >= 0 else cursor
            cursor = u.at + len(u.text)
            if u.letters:
                n = len(u.letters)
                u.start = from_ + first[i] * frame
                u.end = from_ + (last[i + n - 1] + 1) * frame
                i += n
        _trim_words(units)
        return _sentences(seg.text, units) or [seg]


def _trim_words(units: list[_Unit]) -> None:
    """Leaves untimed the morae of a word before a long pause inside it:
    those are what the aligner, made to place every letter, matched to
    the sounds before the word is said."""
    i = 0
    while i < len(units):
        j = i + 1
        while j < len(units) and units[j].joined:
            j += 1
        cut, prev_end = i, None
        for k in range(i, j):
            u = units[k]
            if u.start is None or u.end is None:
                continue
            if prev_end is not None and u.start - prev_end >= _PAUSE:
                cut = k
            prev_end = u.end
        for k in range(i, cut):
            units[k].start = units[k].end = None
        i = j


def _sentences(text: str, units: list[_Unit]) -> list[Timed]:
    """The sentences of a segment's aligned words: parted where a word
    ends one, or a long pause parts two words, each timed from its first
    timed word to its last."""
    groups: list[list[_Unit]] = [[]]
    prev_end: float | None = None
    for u in units:
        current = groups[-1]
        if (
            current
            and not u.joined
            and u.start is not None
            and prev_end is not None
            and u.start - prev_end >= _PAUSE
        ):
            groups.append([])
        groups[-1].append(u)
        if u.end is not None:
            prev_end = u.end
        if u.text and u.text.strip()[-1:] in _ENDS:
            groups.append([])
    out: list[Timed] = []
    pending = 0  # where the text of words not yet timed starts
    for g in groups:
        starts = [u.start for u in g if u.start is not None]
        ends = [u.end for u in g if u.end is not None]
        if not starts or not ends:
            # Its words, untimed, go with the next sentence.
            continue
        end_at = g[-1].at + len(g[-1].text)
        piece = text[pending:end_at].strip()
        pending = end_at
        if piece:
            words = tuple(
                TimedWord(u.start, max(u.end, u.start), u.text)
                for u in g
                if u.start is not None and u.end is not None and u.text.strip()
            )
            out.append(Timed(starts[0], max(ends[-1], starts[0]), piece, words))
    if out and pending < len(text) and text[pending:].strip():
        last = out[-1]
        out[-1] = Timed(last.start, last.end, (last.text + text[pending:]).strip(), last.words)
    return out


# The files of the model, in its Hugging Face repository.
REPOSITORY = "https://huggingface.co/onnx-community/mms-300m-1130-forced-aligner-ONNX/resolve/main/"
MODEL_FILE = "onnx/model_int8.onnx"
VOCAB_FILE = "vocab.json"
