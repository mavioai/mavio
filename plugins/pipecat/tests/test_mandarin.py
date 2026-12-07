from collections.abc import AsyncGenerator
from typing import Any, cast

from kokoro_onnx import Kokoro

from mavio_pipecat import mandarin


def test_phonemes_are_misakis():
    cases = [
        ("你好", "ni↓xau↓"),
        # jieba keeps 行长 a word, whose 行 pypinyin reads háng.
        ("银行行长", "i↗nxa↗ŋxa↗ŋꭧa↓ŋ"),
        ("十分钟。", "ʂɨ↗fə→nꭧʊ→ŋ."),
        ("77%", "pai↓fə→nꭧɨ→ʨʰi→ʂɨ↗ ʨʰi→"),
        ("《星际》", "“ɕi→ŋʨi↘”"),
        ("看Inception吗", "kʰa↘n <Inception> ma"),
    ]
    for text, want in cases:
        got = mandarin.phonemes(text, lambda s: f"<{s.strip()}>")
        assert got == want, f"phonemes of {text!r} = {got!r}, want = {want!r}"


async def test_kokoro_is_given_the_phonemes():
    got: list[tuple[str, dict[str, Any]]] = []

    class Tokenizer:
        def phonemize(self, text: str, lang: str) -> str:
            return f"[{lang}]"

    class Fake:
        voices = ("zf_xiaobei",)
        tokenizer = Tokenizer()

        async def create_stream(self, text: str, **kwargs: Any) -> AsyncGenerator[Any]:
            got.append((text, kwargs))
            yield None

    kokoro = mandarin.MandarinKokoro(cast(Kokoro, Fake()))
    assert kokoro.voices == ("zf_xiaobei",)
    async for _ in kokoro.create_stream("看Up吗", voice="zf_xiaobei", lang="cmn", speed=1.0):
        pass
    want = [
        (
            "kʰa↘n [en-us] ma",
            {"voice": "zf_xiaobei", "lang": "cmn", "speed": 1.0, "is_phonemes": True},
        )
    ]
    assert got == want, f"Kokoro was given {got}, want = {want}"
