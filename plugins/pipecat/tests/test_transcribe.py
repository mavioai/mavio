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
    assert [s.name for s in response.services] == ["speaches", "openai"]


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
                    {"start": 3, "end": 4, "text": "うん", "avg_logprob": -1.7},
                    {
                        "start": 4,
                        "end": 5,
                        "text": "そうね",
                        "avg_logprob": -0.9,
                        "no_speech_prob": 0.7,
                    },
                ],
            },
        )

    t = _transcription(tmp_path, httpx.MockTransport(serve))
    prompt = "x" * 300 + "一ノ瀬"
    response = await t.transcribe_speech(_request("o", language="ja", prompt=prompt), _CTX)
    got = [s.text for s in response.segments]
    assert got == ["一ノ瀬さん", "そうね"], f"segments = {got}"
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
