"""Mandarin phonemes for Kokoro's Chinese voices, written as misaki writes
them: the voices were trained on misaki's, and kokoro-onnx's own, from
espeak-ng's Mandarin rules, read polyphones and tones wrongly and are
written differently, so that the voices spoke with an accent.

The words are cut by jieba, read in pinyin by pypinyin and written in IPA
by misaki's transcription, with its tone marks, as misaki's ZHG2P does
without its 1.1 frontend (the one Kokoro v1.0 was trained on); misaki's
module itself is not imported, as it needs cn2an. Numbers are read as
Piper's Chinese phonemizer reads them, and words in Latin letters, such as
a title, by the English phonemes kokoro-onnx gives them."""

# The Chinese punctuation mapped is fullwidth on purpose.
# ruff: noqa: RUF001

import functools
import logging
import re
from collections.abc import AsyncGenerator, Callable

import jieba  # pyright: ignore[reportMissingTypeStubs]
import numpy as np
from kokoro_onnx import Kokoro
from misaki.transcription import pinyin_to_ipa  # pyright: ignore[reportMissingTypeStubs]
from numpy.typing import NDArray
from piper.phonemize_chinese import ChinesePhonemizer
from pypinyin import Style, lazy_pinyin  # pyright: ignore[reportMissingTypeStubs]
from unicode_rbnf import RbnfEngine

_SEGMENT = re.compile(r"[一-鿿]+|[^一-鿿]+")
_HAN = re.compile(r"[一-鿿]")
_LATIN = re.compile(r"[A-Za-z]")
# misaki's: Chinese punctuation as the model's.
_PUNCTUATION = {
    "、": ", ",
    "，": ", ",
    "。": ". ",
    "．": ". ",
    "！": "! ",
    "：": ": ",
    "；": "; ",
    "？": "? ",
    "«": " “",
    "»": "” ",
    "《": " “",
    "》": "” ",
    "「": " “",
    "」": "” ",
    "【": " “",
    "】": "” ",
    "（": " (",
    "）": ") ",
}
_PUNCTUATION_PATTERN = re.compile("|".join(map(re.escape, _PUNCTUATION)))
# misaki's tone marks, for IPA's tone letters.
_TONES = (("˧˩˧", "↓"), ("˧˥", "↗"), ("˥˩", "↘"), ("˥", "→"))


@functools.cache
def _numbers() -> ChinesePhonemizer:
    """Piper's phonemizer, only to read numbers: it is made without g2pW."""
    numbers = ChinesePhonemizer.__new__(ChinesePhonemizer)
    numbers.number_engine = RbnfEngine.for_language("zh")
    return numbers


def load() -> None:
    """Loads jieba's dictionary, which takes a second, and the numbers'
    rules; done when a voice is made, not as it first speaks."""
    jieba.setLogLevel(logging.WARNING)  # pyright: ignore[reportUnknownMemberType]
    jieba.initialize()  # pyright: ignore[reportUnknownMemberType]
    _numbers()


def _syllable(pinyin: str) -> str:
    ipa = "".join(pinyin_to_ipa(pinyin)[0])  # pyright: ignore[reportUnknownArgumentType]
    for letters, mark in _TONES:
        ipa = ipa.replace(letters, mark)
    # Syllabic ɻ and ɹ, of zhi and zi, are written ɨ.
    return ipa.replace("ɻ̩", "ɨ").replace("ɹ̩", "ɨ")


def _word(word: str) -> str:
    syllables: list[str] = lazy_pinyin(word, style=Style.TONE3, neutral_tone_with_five=True)  # pyright: ignore[reportUnknownVariableType]
    return "".join(_syllable(s) for s in syllables)


def phonemes(text: str, latin: Callable[[str], str]) -> str:
    """Mandarin text's phonemes for Kokoro; latin gives those of words in
    Latin letters."""
    text = _numbers()._numbers_to_words(text)  # pyright: ignore[reportPrivateUsage]
    text = _PUNCTUATION_PATTERN.sub(lambda m: _PUNCTUATION[m.group()], text).strip()
    parts: list[str] = []
    for segment in _SEGMENT.findall(text):
        if _HAN.match(segment):
            words: list[str] = jieba.lcut(segment)  # pyright: ignore[reportUnknownMemberType, reportUnknownVariableType]
            parts.append(" ".join(_word(w) for w in words))
        elif _LATIN.search(segment):
            parts.append(f" {latin(segment).strip()} ")
        else:
            parts.append(segment)
    # misaki drops the non-syllabic mark of its diphthongs.
    return " ".join("".join(parts).replace("̯", "").split())


class MandarinKokoro:
    """kokoro-onnx speaking Mandarin from these phonemes, in place of the
    Kokoro of Pipecat's service, whose run_tts calls create_stream."""

    def __init__(self, kokoro: Kokoro):
        self._kokoro = kokoro
        self.voices = kokoro.voices

    def create_stream(
        self, text: str, *, voice: str, lang: str, speed: float
    ) -> AsyncGenerator[tuple[NDArray[np.float32], int]]:
        tokenizer = self._kokoro.tokenizer
        said = phonemes(text, lambda s: tokenizer.phonemize(s, "en-us"))
        return self._kokoro.create_stream(
            said, voice=voice, lang=lang, speed=speed, is_phonemes=True
        )
