import json
from pathlib import Path
from typing import Any

import numpy as np

from mavio_pipecat.align import Aligner, Romanizer, Timed, ctc_path

_VOCAB = {
    "<blank>": 0,
    "<pad>": 1,
    **{c: i + 2 for i, c in enumerate("abcdefghijklmnopqrstuvwxyz'")},
}
_LETTERS = {k: v for k, v in _VOCAB.items() if len(k) == 1}
# The model's frames, each of 20 milliseconds.
_FRAME = 0.02


def _emission(path: list[int], states: int = len(_VOCAB)) -> np.ndarray:
    """Log probabilities making each frame's token in path by far the most
    likely."""
    e = np.full((len(path), states), -20.0, dtype=np.float32)
    for t, k in enumerate(path):
        e[t, k] = -0.01
    return e


class _Session:
    """An ONNX session answering an emission saying each segment's
    letters at given seconds of the audio."""

    def __init__(self, said: dict[float, str]):
        self.said = said
        self.audio_from = 0.0

    def get_inputs(self) -> list[Any]:
        class _In:
            name = "input_values"

        return [_In()]

    def run(self, _outputs: Any, feeds: dict[str, np.ndarray]) -> list[np.ndarray]:
        frames = feeds["input_values"].shape[1] // 320
        path = [0] * frames
        for at, letters in self.said.items():
            t = round((at - self.audio_from) / _FRAME)
            for i, c in enumerate(letters):
                if 0 <= t + i < frames:
                    path[t + i] = _VOCAB[c]
        return [_emission(path)[None, :]]


def _aligner(tmp_path: Path, session: _Session) -> Aligner:
    (tmp_path / "vocab.json").write_text(json.dumps(_VOCAB))
    a = Aligner(tmp_path, "model.onnx", "vocab.json")
    a._session = session  # pyright: ignore[reportPrivateUsage]
    a._letters = _LETTERS  # pyright: ignore[reportPrivateUsage]
    return a


def test_path_finds_each_token() -> None:
    # Blank, "a" twice, blank, "b", blank: "a" from frame 1 to 2, "b" at 4.
    e = _emission([0, 2, 2, 0, 3, 0])
    first, last, confidence = ctc_path(e, [2, 3])
    assert (first, last) == ([1, 4], [2, 4]), f"got = {first, last}, want = ([1, 4], [2, 4])"
    assert confidence > -1, f"confidence = {confidence}, want = near 0"
    # Tokens the frames do not say are far less likely.
    _, _, wrong = ctc_path(e, [4, 5])
    assert wrong < -6, f"confidence of tokens not said = {wrong}, want < -6"


def test_path_separates_repeated_tokens() -> None:
    e = _emission([2, 0, 2])
    first, last, _ = ctc_path(e, [2, 2])
    assert (first, last) == ([0, 2], [0, 2]), f"got = {first, last}, want = ([0, 2], [0, 2])"


def test_romanizer() -> None:
    r = Romanizer()
    ja = r.units("会長、はい", "ja", _LETTERS)
    assert ja[0].text == "会長", f"got = {[u.text for u in ja]}"
    assert ja[0].letters == [_LETTERS[c] for c in "kaichou"], f"got = {ja[0].letters}"
    kana = r.units("でもちょっと", "ja", _LETTERS)
    assert [u.text for u in kana] == ["で", "も", "ちょ", "っ", "と"], (
        f"got = {[u.text for u in kana]}"
    )
    assert kana[2].letters == [_LETTERS[c] for c in "cho"], f"got = {kana[2].letters}"
    meal = r.units("食べてるご飯", "ja", _LETTERS)
    assert (meal[-1].text, meal[-1].joined) == ("飯", True), f"got = {meal}"
    zh = r.units("你好 ok", "zh-Hans", _LETTERS)
    assert [u.text for u in zh] == ["你", "好", "o", "k"], f"got = {[u.text for u in zh]}"
    assert zh[0].letters == [_LETTERS[c] for c in "ni"], f"got = {zh[0].letters}"
    en = r.units("Café 42 now", "en", _LETTERS)
    assert [u.text for u in en] == ["Café", "42", "now"], f"got = {[u.text for u in en]}"
    assert en[0].letters == [_LETTERS[c] for c in "cafe"] and en[1].letters == []


def test_align_times_by_words_and_splits_at_pauses(tmp_path: Path) -> None:
    # Whisper times "hello world" over 0-6 s; it is said at 1 s, and
    # "again", after a pause of two seconds, at 3.5 s.
    session = _Session({1.0: "hello", 1.4: "world", 3.5: "again"})
    a = _aligner(tmp_path, session)
    pcm = bytes(6 * 16000 * 2)
    got = a.align(pcm, [Timed(0.0, 6.0, "hello world again")], "en")
    assert [t.text for t in got] == ["hello world", "again"], f"got = {got}"
    assert abs(got[0].start - 1.0) < 0.05 and abs(got[0].end - 1.5) < 0.05, f"got = {got[0]}"
    assert abs(got[1].start - 3.5) < 0.05 and abs(got[1].end - 3.6) < 0.05, f"got = {got[1]}"


def test_align_splits_at_sentence_ends(tmp_path: Path) -> None:
    session = _Session({0.5: "hai", 0.7: "soudesu"})
    a = _aligner(tmp_path, session)
    got = a.align(bytes(2 * 16000 * 2), [Timed(0.0, 2.0, "はい。そうです")], "ja")
    assert [t.text for t in got] == ["はい。", "そうです"], f"got = {got}"


def test_align_leaves_what_it_cannot(tmp_path: Path) -> None:
    # Nothing of "hello" is said: its path is too unlikely, and it is left
    # out as made up; digits alone have no letters to align, and a
    # segment of no time cannot be.
    a = _aligner(tmp_path, _Session({}))
    segs = [Timed(0.0, 1.0, "hello"), Timed(1.0, 2.0, "42"), Timed(2.0, 2.0, "now")]
    got = a.align(bytes(2 * 16000 * 2), segs, "en")
    assert got == segs[1:], f"got = {got}, want = {segs[1:]}"


def test_align_times_a_word_from_where_it_is_said(tmp_path: Path) -> None:
    # "de" is matched to a sound a second and a half before the rest of
    # "でもね" is said.
    session = _Session({0.2: "de", 1.8: "mo", 2.0: "ne"})
    a = _aligner(tmp_path, session)
    got = a.align(bytes(3 * 16000 * 2), [Timed(0.0, 3.0, "でもね")], "ja")
    assert [t.text for t in got] == ["でもね"], f"got = {got}"
    assert abs(got[0].start - 1.8) < 0.05, f"got = {got[0]}"


def test_align_keeps_short_word_with_surrounding_speech(tmp_path: Path) -> None:
    # A short word inside a wider segment that also contains untranscribed
    # speech must not be dropped by penalties on frames outside its tokens.
    session = _Session({0.5: "hai", 1.5: "hontounichottomatte"})
    a = _aligner(tmp_path, session)
    got = a.align(bytes(3 * 16000 * 2), [Timed(0.0, 3.0, "はい")], "ja")
    assert [t.text for t in got] == ["はい"], f"got = {got}"
    assert abs(got[0].start - 0.5) < 0.05, f"got = {got[0]}"


def test_made_up() -> None:
    from mavio_pipecat.transcribe import _made_up  # pyright: ignore[reportPrivateUsage]

    for text, want in (
        ("ご視聴ありがとうございました", True),
        ("Thank you for watching!", True),
        ("あああああああああああ", True),
        ("はいはいはいはいはいはい", True),
        ("はいはいはい", False),
        ("いやいやいやいや、待って", False),
        ("一年間頑張りましょうね", False),
    ):
        assert _made_up(text) == want, f"_made_up({text!r}) = {not want}, want = {want}"


def test_romanizer_cantonese_and_unspaced() -> None:
    r = Romanizer()
    yue = r.units("佢哋 去", "yue", _LETTERS)
    assert [u.text for u in yue] == ["佢", "哋", "去"], f"got = {[u.text for u in yue]}"
    assert yue[0].letters == [_LETTERS[c] for c in "keoi"], f"got = {yue[0].letters}"
    th = r.units("สวัสดี ครับ", "th", _LETTERS)
    # Marks go with their letter; only the first letter of a phrase is
    # not joined to the one before.
    assert "".join(u.text for u in th) == "สวัสดีครับ", f"got = {[u.text for u in th]}"
    assert [u.joined for u in th].count(False) == 2, f"got = {[u.joined for u in th]}"
    assert all(len(u.text) <= 2 for u in th), f"got = {[u.text for u in th]}"
