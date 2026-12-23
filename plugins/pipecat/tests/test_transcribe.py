import json
from pathlib import Path
from typing import Any, cast

import httpx
import pytest
from connectrpc.errors import ConnectError
from fakes import FakeSpeaches

from mavio.plugin.v1 import speech_pb2
from mavio_pipecat.config import parse_config
from mavio_pipecat.models import Models
from mavio_pipecat.transcribe import Transcription

_CTX = cast(Any, None)
_TINY = "Systran/faster-whisper-tiny"
# Two seconds of audio.
_PCM = bytes(2 * 16000 * 2)

_KOTOBA = "kotoba-tech/kotoba-whisper-v2.0-faster"
_CONFIG = json.dumps(
    {
        "transcribers": [
            {"id": "w", "service": "speaches", "name": "Whisper", "settings": {"model": _TINY}},
            {"id": "o", "service": "openai", "name": "OpenAI", "settings": {"api_key": "k"}},
            {"id": "off", "service": "openai", "name": "Off", "enabled": False},
            {"id": "k", "service": "speaches", "settings": {"model": _KOTOBA}},
            {"id": "ko", "service": "openai", "settings": {"languages": " ja, ko-KR ,"}},
        ]
    }
)


def _host(requests: list[httpx.Request]) -> httpx.AsyncClient:
    def serve(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        return httpx.Response(200, content=_PCM)

    return httpx.AsyncClient(base_url="http://host", transport=httpx.MockTransport(serve))


def _transcription(
    tmp_path: Path, cloud: httpx.MockTransport | None = None, speaches: FakeSpeaches | None = None
) -> Transcription:
    config = parse_config(_CONFIG)
    return Transcription(
        _host([]),
        Models(tmp_path, speaches),
        lambda: config,
        cloud=(lambda: httpx.AsyncClient(transport=cloud)) if cloud else None,
    )


def _request(transcriber: str, **kwargs: Any) -> speech_pb2.TranscribeSpeechRequest:
    return speech_pb2.TranscribeSpeechRequest(
        transcriber=transcriber, audio=speech_pb2.SpeechAudio(url="/speech/audio/t"), **kwargs
    )


async def test_lists_the_transcribers(tmp_path: Path):
    t = _transcription(tmp_path)
    response = await t.list_transcribers(speech_pb2.ListTranscribersRequest(), _CTX)
    got = [(x.id, x.service, x.enabled, x.ready, list(x.languages)) for x in response.transcribers]
    want: list[tuple[str, str, bool, bool, list[str]]] = [
        ("w", "speaches", True, False, []),
        ("o", "openai", True, True, []),
        ("off", "openai", False, True, []),
        ("k", "speaches", True, False, ["ja"]),
        ("ko", "openai", True, True, ["ja", "ko-KR"]),
    ]
    assert got == want, f"transcribers = {got}, want = {want}"
    from mavio_pipecat.mlx_whisper_engine import MLX_SERVICE, is_supported

    want_services = (
        ["speaches", MLX_SERVICE, "openai"] if is_supported() else ["speaches", "openai"]
    )
    assert [s.name for s in response.services] == want_services


async def test_openai_asks_for_verbose_json(tmp_path: Path):
    asked: list[httpx.Request] = []

    def serve(request: httpx.Request) -> httpx.Response:
        asked.append(request)
        return httpx.Response(
            200,
            json={
                "language": "chinese",
                "segments": [
                    {"start": 0.5, "end": 1.25, "text": " 你好 "},
                    {"start": 1.5, "end": 2, "text": ""},
                ],
            },
        )

    t = _transcription(tmp_path, httpx.MockTransport(serve))
    response = await t.transcribe_speech(_request("o", language="zh-Hans"), _CTX)
    assert response.language == "zh"
    got = [
        (s.start.ToTimedelta().total_seconds(), s.end.ToTimedelta().total_seconds(), s.text)
        for s in response.segments
    ]
    assert got == [(0.5, 1.25, "你好")], f"segments = {got}"
    body = asked[0].content
    assert asked[0].url.path == "/v1/audio/transcriptions"
    assert asked[0].headers["authorization"] == "Bearer k"
    for want in [b"verbose_json", b'name="language"\r\n\r\nzh', b"RIFF"]:
        assert want in body, f"the request lacks {want!r}"


async def test_openai_prompts_and_drops_what_whisper_doubts(tmp_path: Path):
    asked: list[httpx.Request] = []

    def serve(request: httpx.Request) -> httpx.Response:
        asked.append(request)
        return httpx.Response(
            200,
            json={
                "language": "japanese",
                "segments": [
                    {"start": 0, "end": 1, "text": "一ノ瀬さん", "avg_logprob": -0.3},
                    {"start": 1, "end": 2, "text": "ありがとう" * 2, "compression_ratio": 3.1},
                    {
                        "start": 2,
                        "end": 3,
                        "text": "ご視聴ありがとうございました",
                        "avg_logprob": -1.2,
                        "no_speech_prob": 0.8,
                    },
                    {"start": 3, "end": 4, "text": "うん", "avg_logprob": -2.2},
                    {
                        "start": 4,
                        "end": 5,
                        "text": "そうね",
                        "avg_logprob": -0.9,
                        "no_speech_prob": 0.7,
                    },
                    {"start": 5, "end": 6, "text": "はい", "avg_logprob": -1.7},
                ],
            },
        )

    t = _transcription(tmp_path, httpx.MockTransport(serve))
    prompt = "x" * 300 + "一ノ瀬"
    response = await t.transcribe_speech(_request("o", language="ja", prompt=prompt), _CTX)
    got = [s.text for s in response.segments]
    assert got == ["一ノ瀬さん", "そうね", "はい"], f"segments = {got}"
    want = ('name="prompt"\r\n\r\n' + prompt[-200:]).encode()
    assert want in asked[0].content, "the request lacks the prompt's end"


async def test_openai_failures_carry_codes(tmp_path: Path):
    t = _transcription(
        tmp_path, httpx.MockTransport(lambda _r: httpx.Response(401, text="bad key"))
    )
    with pytest.raises(ConnectError) as e:
        await t.transcribe_speech(_request("o", translate=True), _CTX)
    assert e.value.code.name == "UNAUTHENTICATED"
    with pytest.raises(ConnectError) as e:
        await t.transcribe_speech(_request("off"), _CTX)
    assert e.value.code.name == "NOT_FOUND"


async def test_whisper_asks_its_container(tmp_path: Path):
    asked: list[httpx.Request] = []

    def serve(request: httpx.Request) -> httpx.Response:
        asked.append(request)
        language = "japanese" if b'name="language"' not in request.content else "english"
        return httpx.Response(
            200,
            json={"language": language, "segments": [{"start": 0, "end": 1.5, "text": " Hello "}]},
        )

    t = _transcription(tmp_path, httpx.MockTransport(serve), FakeSpeaches(_TINY))
    response = await t.transcribe_speech(_request("w", language="en-US"), _CTX)
    assert (response.language, [s.text for s in response.segments]) == ("en", ["Hello"])
    assert str(asked[0].url) == "http://speaches:8000/v1/audio/transcriptions"
    assert "authorization" not in asked[0].headers
    for want in [
        _TINY.encode(),
        b'name="vad_filter"\r\n\r\ntrue',
        b'name="without_timestamps"\r\n\r\nfalse',
        b'name="language"\r\n\r\nen',
    ]:
        assert want in asked[0].content, f"the request lacks {want!r}"
    detected = await t.detect_speech_language(
        speech_pb2.DetectSpeechLanguageRequest(
            transcriber="w", audio=speech_pb2.SpeechAudio(url="/speech/audio/t")
        ),
        _CTX,
    )
    assert detected.language == "ja"
    await t.transcribe_speech(_request("w", translate=True), _CTX)
    assert asked[-1].url.path == "/v1/audio/translations"


async def test_whisper_without_its_model_or_container_fails(tmp_path: Path):
    t = _transcription(tmp_path, speaches=FakeSpeaches())
    with pytest.raises(ConnectError) as e:
        await t.transcribe_speech(_request("w"), _CTX)
    assert e.value.code.name == "FAILED_PRECONDITION"
    t = _transcription(tmp_path, speaches=FakeSpeaches(_TINY, address=""))
    with pytest.raises(ConnectError) as e:
        await t.transcribe_speech(_request("w"), _CTX)
    assert e.value.code.name == "UNAVAILABLE"


async def test_whisper_skips_audio_without_speech(tmp_path: Path):
    # speaches answers 500 for audio of 30 seconds or more without speech.
    speech: list[Any] = []

    def serve(request: httpx.Request) -> httpx.Response:
        if request.url.path == "/v1/audio/speech/timestamps":
            if b'name="threshold"\r\n\r\n0.5' in request.content:
                assert b'name="min_silence_duration_ms"\r\n\r\n160' in request.content
            return httpx.Response(200, json=speech)
        return httpx.Response(500, text="Internal Server Error")

    t = _transcription(tmp_path, httpx.MockTransport(serve), FakeSpeaches(_TINY))
    detect = speech_pb2.DetectSpeechLanguageRequest(
        transcriber="w", audio=speech_pb2.SpeechAudio(url="/speech/audio/t")
    )
    assert (await t.detect_speech_language(detect, _CTX)).language == ""
    response = await t.transcribe_speech(_request("w"), _CTX)
    assert list(response.segments) == []
    # With speech, the failure is the transcription's.
    speech.append({"start": 0, "end": 1000})
    with pytest.raises(ConnectError) as e:
        await t.transcribe_speech(_request("w"), _CTX)
    assert e.value.code.name == "UNAVAILABLE"


async def test_whisper_recovers_quiet_speech(tmp_path: Path):
    calls: list[str] = []

    def serve(request: httpx.Request) -> httpx.Response:
        if request.url.path == "/v1/audio/speech/timestamps":
            if b'name="threshold"\r\n\r\n0.3' in request.content:
                return httpx.Response(
                    200, json=[{"start": 0, "end": 800}, {"start": 1000, "end": 1800}]
                )
            return httpx.Response(200, json=[{"start": 0, "end": 800}])
        calls.append(request.url.path)
        if len(calls) == 1:
            return httpx.Response(
                200,
                json={
                    "language": "japanese",
                    "segments": [{"start": 0.0, "end": 0.8, "text": "loud"}],
                },
            )
        return httpx.Response(
            200,
            json={
                "language": "japanese",
                "segments": [{"start": 0.0, "end": 2.0, "text": "quiet"}],
            },
        )

    t = _transcription(tmp_path, httpx.MockTransport(serve), FakeSpeaches(_TINY))
    response = await t.transcribe_speech(_request("w", language="ja"), _CTX)
    got = [
        (
            round(s.start.ToTimedelta().total_seconds(), 2),
            round(s.end.ToTimedelta().total_seconds(), 2),
            s.text,
        )
        for s in response.segments
    ]
    assert got == [(0.0, 0.8, "loud"), (1.0, 1.8, "quiet")], f"got = {got}"


async def test_distilled_splits_into_short_clips_without_prompt(tmp_path: Path):
    transcriptions: list[httpx.Request] = []

    def serve(request: httpx.Request) -> httpx.Response:
        if request.url.path == "/v1/audio/speech/timestamps":
            assert b'name="max_speech_duration_s"\r\n\r\n12' in request.content
            if b'name="threshold"\r\n\r\n0.3' in request.content:
                return httpx.Response(
                    200, json=[{"start": 0, "end": 800}, {"start": 1000, "end": 1800}]
                )
            return httpx.Response(200, json=[{"start": 0, "end": 800}])
        transcriptions.append(request)
        text = "first" if len(transcriptions) == 1 else "second"
        return httpx.Response(
            200,
            json={"language": "japanese", "segments": [{"start": 0.0, "end": 5.0, "text": text}]},
        )

    t = _transcription(tmp_path, httpx.MockTransport(serve), FakeSpeaches(_KOTOBA))
    response = await t.transcribe_speech(_request("k", language="ja", prompt="田中美咲"), _CTX)
    got = [
        (
            round(s.start.ToTimedelta().total_seconds(), 2),
            round(s.end.ToTimedelta().total_seconds(), 2),
            s.text,
        )
        for s in response.segments
    ]
    assert got == [(0.0, 0.8, "first"), (1.0, 1.8, "second")], f"got = {got}"
    assert len(transcriptions) == 2
    for req in transcriptions:
        assert b'name="prompt"' not in req.content, "distilled model must not receive a prompt"


def test_pack_spans_merges_nearby_without_crossing_avoid():
    from mavio_pipecat.transcribe import _pack_spans  # pyright: ignore[reportPrivateUsage]

    # Adjacent spans within max_gap and max_len merge.
    assert _pack_spans([(0.0, 1.0), (1.8, 3.0), (3.5, 5.0)], max_len=12.0, max_gap=1.5) == [
        (0.0, 5.0)
    ]
    # Spans separated by a blocked span do not merge across it.
    assert _pack_spans([(0.0, 1.0), (2.5, 3.5)], max_len=12.0, max_gap=2.0, avoid=[(1.2, 2.2)]) == [
        (0.0, 1.0),
        (2.5, 3.5),
    ]
    # Spans exceeding max_len split into separate clips.
    assert _pack_spans([(0.0, 7.0), (7.5, 14.0)], max_len=12.0, max_gap=1.5) == [
        (0.0, 7.0),
        (7.5, 14.0),
    ]


async def test_mlx_whisper_transcribes_and_checks_ready(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
):
    from mavio_pipecat import transcribe as tr_mod
    from mavio_pipecat.mlx_whisper_engine import MLX_MODELS, MLX_SERVICE, is_supported

    if not is_supported():
        pytest.skip("mlx-whisper is only registered on Apple Silicon macOS")
    model_id = MLX_MODELS[0][0]
    cfg = parse_config(
        json.dumps(
            {
                "transcribers": [
                    {
                        "id": "mlx",
                        "service": MLX_SERVICE,
                        "name": "MLX",
                        "settings": {"model": model_id},
                    }
                ]
            }
        )
    )
    models = Models(tmp_path)
    t = Transcription(_host([]), models, lambda: cfg)
    # Not downloaded yet -> FAILED_PRECONDITION.
    with pytest.raises(ConnectError) as e:
        await t.transcribe_speech(_request("mlx", language="ja"), _CTX)
    assert e.value.code.name == "FAILED_PRECONDITION"

    # Mark model downloaded and mock transcribe_pcm.
    folder = models.mlx_whisper(model_id)
    folder.mkdir(parents=True)
    (folder / "config.json").write_text("{}")
    (folder / ".ready").write_text(model_id)

    def fake_pcm(
        model_path: Path, pcm: bytes, language: str | None, translate: bool, prompt: str = ""
    ) -> tuple[str, list[dict[str, Any]]]:
        assert model_path == folder
        assert language == "ja" and not translate
        return "ja", [{"start": 0.2, "end": 1.4, "text": "こんにちは", "avg_logprob": -0.2}]

    monkeypatch.setattr(tr_mod, "mlx_transcribe_pcm", fake_pcm)
    resp = await t.transcribe_speech(_request("mlx", language="ja", prompt="田中"), _CTX)
    assert resp.language == "ja"
    assert [s.text for s in resp.segments] == ["こんにちは"]
