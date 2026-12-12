"""Subtitle transcription (SPEECH_TO_TEXT, docs/assistant.md §8.9): the
transcribers of the plugin's settings, on Whisper in its speaches
container or another OpenAI-compatible transcription API, answering
verbose_json; one video at a time, so that voice sessions keep their
latency."""

import asyncio
import io
import wave
from collections.abc import Callable
from dataclasses import dataclass
from typing import Any, cast

import httpx
from connectrpc.code import Code
from connectrpc.errors import ConnectError
from connectrpc.request import RequestContext
from google.protobuf.duration_pb2 import Duration
from loguru import logger

from mavio.plugin.v1 import speech_pb2
from mavio_pipecat.align import Timed
from mavio_pipecat.config import Config, Engine
from mavio_pipecat.languages import tag_of, whisper_code
from mavio_pipecat.models import Models
from mavio_pipecat.services import Catalog
from mavio_pipecat.speaches import CONTAINER, SpeachesError

# The audio's rate and sample size.
_RATE = 16000
_BYTES = 2
# The audio a service is sent at once, under OpenAI's 25 MB.
_CHUNK = 10 * 60 * _RATE * _BYTES
# What language detection hears.
_DETECT_SECONDS = 30
# Whisper's prompt is at most 224 tokens; a character of Japanese or
# Chinese may take two.
_PROMPT_CHARS = 200
# Segments Whisper itself doubts, as its decoding's thresholds: text too
# repetitive to be speech, or heard where it thinks nothing is said with
# little confidence, or with very little confidence anyway. Such text is
# what Whisper makes up over silence, breathing or music.
_COMPRESSION_RATIO = 2.4
_NO_SPEECH = 0.6
_NO_SPEECH_LOGPROB = -1.0
_LOGPROB = -1.5
# What Whisper, trained on videos' subtitles, writes over silence or
# music: their closing lines and credits.
_MADE_UP = (
    "ご視聴ありがとうございました",
    "チャンネル登録",
    "高評価",
    "字幕提供",
    "請不吝點贊",
    "请不吝点赞",
    "订阅",
    "字幕由",
    "字幕志愿者",
    "amara.org",
    "thank you for watching",
    "thanks for watching",
    "please subscribe",
    "subtitles by",
    "시청해주셔서 감사합니다",
    "구독과 좋아요",
)
# A segment of nothing but a phrase said this many times over is Whisper
# repeating itself: people say a word thrice ("はいはいはい"), seldom
# six times.
_REPEATS = 6
# How long the aligner's model stays loaded after a transcription.
_ALIGNER_IDLE = 300.0


@dataclass(frozen=True)
class Segment:
    start: float
    end: float
    text: str


def _duration(seconds: float) -> Duration:
    d = Duration()
    d.FromNanoseconds(round(seconds * 1e9))
    return d


def _doubtful(s: dict[str, Any]) -> bool:
    """Whether Whisper's segment is likely made up, as its scores tell;
    services that do not score segments are taken at their word."""
    ratio = s.get("compression_ratio")
    logprob = s.get("avg_logprob")
    no_speech = s.get("no_speech_prob")
    if isinstance(ratio, (int, float)) and ratio > _COMPRESSION_RATIO:
        return True
    if isinstance(logprob, (int, float)):
        if logprob < _LOGPROB:
            return True
        if isinstance(no_speech, (int, float)) and no_speech > _NO_SPEECH:
            return logprob < _NO_SPEECH_LOGPROB
    return False


def _made_up(text: str) -> bool:
    """Whether a segment's text is what Whisper writes when nothing is
    said: a subtitle's closing line or credit, or a phrase repeated over
    and over."""
    plain = text.lower()
    if any(p in plain for p in _MADE_UP):
        return True
    compact = "".join(c for c in plain if c.isalnum())
    for size in range(1, len(compact) // _REPEATS + 1):
        times = len(compact) // size
        if compact[:size] * times == compact[: size * times] and len(compact) - size * times < size:
            return True
    return False


def _prompt(text: str) -> str:
    """The end of text, as much of it as a prompt holds."""
    return text[-_PROMPT_CHARS:].lstrip()


def _wav(pcm: bytes) -> bytes:
    out = io.BytesIO()
    with wave.open(out, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(_BYTES)
        w.setframerate(_RATE)
        w.writeframes(pcm)
    return out.getvalue()


class Transcription:
    """SpeechToTextService over the configured transcribers.

    host reads the audio from the host API; models holds Whisper's
    models and its container; cloud makes the HTTP client of the services.
    """

    def __init__(
        self,
        host: httpx.AsyncClient,
        models: Models,
        config: Callable[[], Config],
        *,
        cloud: Callable[[], httpx.AsyncClient] | None = None,
    ):
        self._host = host
        self._models = models
        self._config = config
        self._catalog = Catalog()
        self._cloud = cloud or (lambda: httpx.AsyncClient(timeout=httpx.Timeout(30, read=600)))
        # One video at a time.
        self._lock = asyncio.Lock()
        self._release: asyncio.TimerHandle | None = None

    def _ready(self, engine: Engine) -> bool:
        service = self._catalog.transcription.get(engine.service)
        return service is not None and all(
            self._models.ready(m) for m in service.models(service.values(engine.settings))
        )

    async def list_transcribers(
        self, request: speech_pb2.ListTranscribersRequest, ctx: RequestContext[Any, Any]
    ) -> speech_pb2.ListTranscribersResponse:
        services = self._catalog.transcription.values()
        return speech_pb2.ListTranscribersResponse(
            services=[
                speech_pb2.TranscriptionServiceInfo(
                    name=s.name,
                    display_name=s.display_name,
                    settings=[f.proto() for f in s.settings],
                )
                for s in services
            ],
            transcribers=[
                speech_pb2.TranscriberInfo(
                    id=e.id,
                    name=e.name or self._catalog.transcription[e.service].display_name,
                    service=e.service,
                    enabled=e.enabled,
                    ready=await asyncio.to_thread(self._ready, e),
                    languages=self._languages(e),
                    translates=True,
                    quality=self._quality(e),
                )
                for e in self._config().transcribers
            ],
        )

    def _languages(self, engine: Engine) -> list[str]:
        """The languages an engine transcribes, empty for any."""
        service = self._catalog.transcription[engine.service]
        return service.languages(service.values(engine.settings))

    def _quality(self, engine: Engine) -> int:
        """How well an engine transcribes, 0 when unknown."""
        service = self._catalog.transcription[engine.service]
        return service.quality(service.values(engine.settings))

    def _engine(self, transcriber: str) -> tuple[Engine, dict[str, Any]]:
        for e in self._config().transcribers:
            if e.id == transcriber and e.enabled:
                service = self._catalog.transcription[e.service]
                return e, service.values(e.settings)
        raise ConnectError(Code.NOT_FOUND, f"no transcriber {transcriber!r}")

    async def _audio(self, audio: speech_pb2.SpeechAudio) -> bytes:
        try:
            r = await self._host.get(audio.url, timeout=httpx.Timeout(30, read=None))
            r.raise_for_status()
        except httpx.HTTPError as e:
            raise ConnectError(Code.UNAVAILABLE, f"read the audio: {e}") from e
        pcm = r.content
        if audio.HasField("limit"):
            pcm = pcm[: int(audio.limit.ToTimedelta().total_seconds() * _RATE) * _BYTES]
        return pcm

    async def transcribe_speech(
        self, request: speech_pb2.TranscribeSpeechRequest, ctx: RequestContext[Any, Any]
    ) -> speech_pb2.TranscribeSpeechResponse:
        engine, settings = self._engine(request.transcriber)
        language = whisper_code(request.language) if request.language else None
        async with self._lock:
            pcm = await self._audio(request.audio)
            detected, segments = await self._openai(
                await self._settings(engine, settings),
                pcm,
                language,
                request.translate,
                request.prompt,
                align=not request.translate,
            )
        return speech_pb2.TranscribeSpeechResponse(
            language=tag_of(detected),
            segments=[
                speech_pb2.SpeechSegment(
                    start=_duration(s.start), end=_duration(s.end), text=s.text
                )
                for s in segments
                if s.text
            ],
        )

    async def detect_speech_language(
        self, request: speech_pb2.DetectSpeechLanguageRequest, ctx: RequestContext[Any, Any]
    ) -> speech_pb2.DetectSpeechLanguageResponse:
        engine, settings = self._engine(request.transcriber)
        async with self._lock:
            pcm = (await self._audio(request.audio))[: _DETECT_SECONDS * _RATE * _BYTES]
            detected, _ = await self._openai(
                await self._settings(engine, settings), pcm, None, False
            )
        return speech_pb2.DetectSpeechLanguageResponse(language=tag_of(detected))

    async def _settings(self, engine: Engine, settings: dict[str, Any]) -> dict[str, Any]:
        """The OpenAI-compatible settings of an engine: Whisper's are its
        container's, once its model is downloaded."""
        if engine.service != CONTAINER:
            return settings
        speaches = self._models.speaches
        try:
            base_url = speaches.base_url
        except SpeachesError as e:
            raise ConnectError(Code.UNAVAILABLE, str(e)) from e
        if not await asyncio.to_thread(speaches.has, settings["model"]):
            raise ConnectError(
                Code.FAILED_PRECONDITION, f"the Whisper model {settings['model']} is not downloaded"
            )
        return {"base_url": base_url, "model": settings["model"], "vad_filter": True}

    async def _silent(self, base: str, wav: bytes) -> bool:
        """Whether speaches' VAD, with the options its transcriptions use,
        finds no speech in wav; asked on a connection of its own, as
        speaches closes the one its failure was answered on."""
        try:
            async with self._cloud() as http:
                r = await http.post(
                    base + "/audio/speech/timestamps",
                    data={
                        "threshold": "0.5",
                        "min_silence_duration_ms": "160",
                        "max_speech_duration_s": "30",
                        "speech_pad_ms": "400",
                    },
                    files={"file": ("audio.wav", wav, "audio/wav")},
                )
        except httpx.HTTPError:
            return False
        return r.status_code == 200 and r.json() == []

    async def _openai(
        self,
        settings: dict[str, Any],
        pcm: bytes,
        language: str | None,
        translate: bool,
        prompt: str = "",
        *,
        align: bool = False,
    ) -> tuple[str, list[Segment]]:
        """Transcribes with an OpenAI-compatible service, ten minutes at a
        time, asking for verbose_json's segments; speaches also takes
        vad_filter, skipping what is not speech. The prompt goes with every
        ten minutes; what the previous ten said is not carried on, as
        distilled models such as kotoba-whisper, given it, transcribe next
        to nothing. Segments Whisper doubts are left out; when align, those
        left are timed by their words and split into sentences, once the
        aligner is downloaded."""
        base = str(settings["base_url"]).rstrip("/")
        url = base + ("/audio/translations" if translate else "/audio/transcriptions")
        headers = (
            {"Authorization": f"Bearer {settings['api_key']}"} if settings.get("api_key") else {}
        )
        detected = ""
        out: list[Segment] = []
        async with self._cloud() as http:
            for offset in range(0, max(len(pcm), 1), _CHUNK):
                data: dict[str, str] = {
                    "model": settings["model"],
                    "response_format": "verbose_json",
                    "timestamp_granularities[]": "segment",
                }
                if language and not translate:
                    data["language"] = language
                if prompt:
                    data["prompt"] = _prompt(prompt)
                if settings.get("vad_filter"):
                    # speaches: skip what is not speech, and time what is
                    # said a sentence at a time rather than a clip of up
                    # to 30 seconds its VAD makes at a time.
                    data["vad_filter"] = "true"
                    data["without_timestamps"] = "false"
                wav = _wav(pcm[offset : offset + _CHUNK])
                try:
                    r = await http.post(
                        url,
                        headers=headers,
                        data=data,
                        files={"file": ("audio.wav", wav, "audio/wav")},
                    )
                except httpx.HTTPError as e:
                    raise ConnectError(Code.UNAVAILABLE, f"transcription: {e}") from e
                if (
                    r.status_code == 500
                    and settings.get("vad_filter")
                    and await self._silent(base, wav)
                ):
                    # speaches fails on audio of 30 seconds or more in
                    # which its VAD finds no speech: there is none to
                    # transcribe.
                    continue
                if r.status_code != 200:
                    code = {
                        401: Code.UNAUTHENTICATED,
                        403: Code.PERMISSION_DENIED,
                        429: Code.RESOURCE_EXHAUSTED,
                    }.get(r.status_code, Code.UNAVAILABLE)
                    raise ConnectError(code, f"transcription: {r.status_code} {r.text[:200]}")
                body = cast(dict[str, Any], r.json())
                detected = detected or str(body.get("language", ""))
                start = offset / (_RATE * _BYTES)
                chunk = pcm[offset : offset + _CHUNK]
                said: list[Timed] = []
                for s in cast(list[dict[str, Any]], body.get("segments") or []):
                    text = str(s.get("text", "")).strip()
                    if not text or _doubtful(s) or _made_up(text):
                        continue
                    said.append(Timed(float(s["start"]), float(s["end"]), text))
                if not body.get("segments") and body.get("text"):
                    end = len(chunk) / (_RATE * _BYTES)
                    said.append(Timed(0.0, end, str(body["text"]).strip()))
                if align and said:
                    said = await self._align(chunk, said, language or tag_of(detected))
                out.extend(Segment(start + t.start, start + t.end, t.text) for t in said)
        return detected, out

    async def _align(self, pcm: bytes, said: list[Timed], language: str) -> list[Timed]:
        """said, timed by its words in pcm when the aligner is downloaded
        and the language known; as it is otherwise, or if aligning fails.
        The aligner's model is released once transcriptions stop for a
        while."""
        aligner = self._models.aligner
        if not language or not await asyncio.to_thread(aligner.ready):
            return said
        if self._release is not None:
            self._release.cancel()
        try:
            return await asyncio.to_thread(aligner.align, pcm, said, language)
        except Exception as e:
            logger.warning(f"aligning the transcription failed: {e!r}")
            return said
        finally:
            loop = asyncio.get_running_loop()
            self._release = loop.call_later(
                _ALIGNER_IDLE, lambda: loop.run_in_executor(None, aligner.release)
            )
