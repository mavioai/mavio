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
from mavio_pipecat.align import Timed, TimedWord
from mavio_pipecat.config import Config, Engine
from mavio_pipecat.languages import tag_of, whisper_code
from mavio_pipecat.mlx_whisper_engine import (
    MLX_SERVICE,
)
from mavio_pipecat.mlx_whisper_engine import (
    transcribe_pcm as mlx_transcribe_pcm,
)
from mavio_pipecat.models import VOCAL_SEPARATOR, Models, mlx_whisper_model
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
# what Whisper makes up over silence, breathing or music. In
# BatchedInferencePipeline, no_speech_prob is evaluated at the start of a
# chunk and shared across its subsegments, so only a high no_speech_prob
# paired with low logprob is rejected.
_COMPRESSION_RATIO = 2.4
_NO_SPEECH = 0.8
_NO_SPEECH_LOGPROB = -1.0
_LOGPROB = -2.0
# Sensitive Silero VAD options used to recover quiet, whispered or
# BGM-masked speech that speaches' hardcoded 0.5 threshold drops.
_SENSITIVE_VAD_THRESHOLD = 0.30
_SENSITIVE_VAD_NEG_THRESHOLD = 0.18
_SENSITIVE_MIN_SILENCE_MS = 400
_SENSITIVE_SPEECH_PAD_MS = 300
_MIN_QUIET_GAP = 0.8
_PACK_LOUD_GAP = 1.5
_PACK_QUIET_GAP = 3.0
# Distilled Whisper models (such as kotoba-whisper) are trained on short
# utterances (<=15 s) and truncate or drop speech after pauses when fed
# speaches' 30 s merged chunks. Separating packed <=12 s clips by >30 s of
# silence inside one WAV keeps speaches from merging them while still
# letting BatchedInferencePipeline decode 8 clips at a time.
_DISTILLED_MAX_SPEECH_S = 12
_STANDARD_MAX_SPEECH_S = 25
_BATCH_GAP_S = 30.5
_BATCH_MAX_CLIPS = 16
# Quiet-speech clips (<0.5 VAD) are joined with short silence into a single
# <28 s WAV so speaches' <30 s fallback transcribes all of them in one
# Whisper encoder pass instead of paying ~6-7 s per 1 s clip on CPU.
_QUIET_JOIN_MAX_S = 28.0
_QUIET_JOIN_GAP_S = 0.5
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
    words: tuple[TimedWord, ...] = ()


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


def _is_distilled(model: str) -> bool:
    """Whether a Whisper model is a distilled variant (such as
    kotoba-whisper or distil-whisper) that truncates long multi-utterance
    chunks and degrades when given an initial prompt."""
    low = model.lower()
    return "kotoba-whisper" in low or "distil" in low


def _uncovered_spans(
    sensitive: list[tuple[float, float]],
    covered: list[tuple[float, float]],
    *,
    min_len: float = _MIN_QUIET_GAP,
    max_len: float = _STANDARD_MAX_SPEECH_S,
) -> list[tuple[float, float]]:
    """Sub-spans of sensitive not covered by covered, at least min_len
    long and each at most max_len long."""
    out: list[tuple[float, float]] = []
    for ss, se in sensitive:
        parts = [(ss, se)]
        for cs, ce in covered:
            if ce <= ss or cs >= se:
                continue
            nxt: list[tuple[float, float]] = []
            for a, b in parts:
                if ce <= a or cs >= b:
                    nxt.append((a, b))
                else:
                    if cs > a:
                        nxt.append((a, cs))
                    if ce < b:
                        nxt.append((ce, b))
            parts = nxt
        for a, b in parts:
            while b - a > max_len:
                out.append((a, a + max_len))
                a += max_len
            if b - a >= min_len:
                out.append((a, b))
    return out


def _pack_spans(
    spans: list[tuple[float, float]],
    *,
    max_len: float,
    max_gap: float,
    avoid: list[tuple[float, float]] | None = None,
) -> list[tuple[float, float]]:
    """Merges adjacent spans whose gap is at most max_gap and whose
    combined length stays within max_len, without bridging across any
    span in avoid. Packing avoids paying a full 30 s Whisper encoder
    pass on every 0.5-1.5 s fragment."""
    if not spans:
        return []
    ordered = sorted(spans)
    blocked = avoid or []
    out: list[tuple[float, float]] = [ordered[0]]
    for a, b in ordered[1:]:
        pa, pb = out[-1]
        if (
            a - pb <= max_gap
            and b - pa <= max_len
            and not any(cs < a and ce > pb for cs, ce in blocked)
        ):
            out[-1] = (pa, max(pb, b))
        else:
            out.append((a, b))
    return out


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
        self._vocal_release: asyncio.TimerHandle | None = None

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
            vad_pcm: bytes | None = None
            if request.vocal_separation and pcm:
                vad_pcm = await self._separate_vocals(pcm)
            if engine.service == MLX_SERVICE:
                detected, segments = await self._mlx(
                    settings,
                    pcm,
                    language,
                    request.translate,
                    request.prompt,
                    align=not request.translate,
                    vad_pcm=vad_pcm,
                )
            else:
                detected, segments = await self._openai(
                    await self._settings(engine, settings),
                    pcm,
                    language,
                    request.translate,
                    request.prompt,
                    align=not request.translate,
                    vad_pcm=vad_pcm,
                )
        return speech_pb2.TranscribeSpeechResponse(
            language=tag_of(detected),
            segments=[
                speech_pb2.SpeechSegment(
                    start=_duration(s.start),
                    end=_duration(s.end),
                    text=s.text,
                    words=[
                        speech_pb2.SpeechWord(
                            start=_duration(w.start), end=_duration(w.end), text=w.text
                        )
                        for w in s.words
                        if w.text
                    ],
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
            if engine.service == MLX_SERVICE:
                detected, _ = await self._mlx(settings, pcm, None, False)
            else:
                detected, _ = await self._openai(
                    await self._settings(engine, settings), pcm, None, False, detect=True
                )
        return speech_pb2.DetectSpeechLanguageResponse(language=tag_of(detected))

    async def _mlx(
        self,
        settings: dict[str, Any],
        pcm: bytes,
        language: str | None,
        translate: bool,
        prompt: str = "",
        *,
        align: bool = False,
        vad_pcm: bytes | None = None,
    ) -> tuple[str, list[Segment]]:
        """Transcribes in-process on Apple Silicon Metal via mlx-whisper."""
        model = str(settings["model"])
        if not await asyncio.to_thread(self._models.ready, mlx_whisper_model(model)):
            raise ConnectError(
                Code.FAILED_PRECONDITION, f"the MLX Whisper model {model} is not downloaded"
            )
        model_path = self._models.mlx_whisper(model)
        chunk_dur = len(pcm) / (_RATE * _BYTES)
        use_prompt = _prompt(prompt) if prompt and not _is_distilled(model) else ""
        try:
            call_kwargs = {"vad_pcm": vad_pcm} if vad_pcm is not None else {}
            detected, raw_segments = await asyncio.to_thread(
                mlx_transcribe_pcm,
                model_path,
                pcm,
                language,
                translate,
                use_prompt,
                **call_kwargs,
            )
        except Exception as e:
            raise ConnectError(Code.UNAVAILABLE, f"mlx-whisper transcription: {e}") from e
        said = self._parse_segments({"segments": raw_segments}, chunk_dur)
        if align and said:
            said = await self._align(pcm, said, language or tag_of(detected))
        return detected, [Segment(t.start, t.end, t.text, t.words) for t in said]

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

    async def _vad_timestamps(
        self,
        base: str,
        wav: bytes,
        *,
        threshold: float,
        min_silence_ms: int,
        max_speech_s: float,
        speech_pad_ms: int,
        neg_threshold: float | None = None,
    ) -> list[tuple[float, float]] | None:
        """Speech spans in seconds from speaches' Silero VAD endpoint, or
        None if the endpoint is unavailable or returns an unexpected body."""
        data = {
            "threshold": str(threshold),
            "min_silence_duration_ms": str(min_silence_ms),
            "max_speech_duration_s": str(max_speech_s),
            "speech_pad_ms": str(speech_pad_ms),
        }
        if neg_threshold is not None:
            data["neg_threshold"] = str(neg_threshold)
        try:
            async with self._cloud() as http:
                r = await http.post(
                    base + "/audio/speech/timestamps",
                    data=data,
                    files={"file": ("audio.wav", wav, "audio/wav")},
                )
        except httpx.HTTPError:
            return None
        if r.status_code != 200:
            return None
        body = r.json()
        if not isinstance(body, list):
            return None
        spans: list[tuple[float, float]] = []
        for raw in cast(list[Any], body):
            if isinstance(raw, dict) and "start" in raw and "end" in raw:
                item = cast(dict[str, Any], raw)
                s = float(item["start"]) / 1000.0
                e = float(item["end"]) / 1000.0
                if e > s:
                    spans.append((s, e))
        return spans

    async def _silent(self, base: str, wav: bytes) -> bool:
        """Whether speaches' VAD, with the options its transcriptions use,
        finds no speech in wav; asked on a connection of its own, as
        speaches closes the one its failure was answered on."""
        spans = await self._vad_timestamps(
            base,
            wav,
            threshold=0.5,
            min_silence_ms=160,
            max_speech_s=30,
            speech_pad_ms=400,
        )
        return spans == []

    def _parse_segments(
        self, body: dict[str, Any], clip_duration: float, offset_s: float = 0.0
    ) -> list[Timed]:
        """Filters Whisper's verbose_json segments, clamping their times
        to [0, clip_duration] and shifting them by offset_s."""
        said: list[Timed] = []
        for s in cast(list[dict[str, Any]], body.get("segments") or []):
            text = str(s.get("text", "")).strip()
            if not text or _doubtful(s) or _made_up(text):
                continue
            seg_start = max(0.0, min(float(s["start"]), clip_duration))
            seg_end = max(seg_start, min(float(s["end"]), clip_duration))
            words: list[TimedWord] = []
            for raw_w in cast(list[dict[str, Any]], s.get("words") or []):
                w_text = str(raw_w.get("word") or raw_w.get("text") or "").strip()
                if not w_text or "start" not in raw_w or "end" not in raw_w:
                    continue
                ws = max(0.0, min(float(raw_w["start"]), clip_duration))
                we = max(ws, min(float(raw_w["end"]), clip_duration))
                words.append(TimedWord(offset_s + ws, offset_s + we, w_text))
            said.append(Timed(offset_s + seg_start, offset_s + seg_end, text, tuple(words)))
        if not body.get("segments") and body.get("text"):
            text = str(body["text"]).strip()
            if text and not _made_up(text):
                said.append(Timed(offset_s, offset_s + clip_duration, text))
        return said

    async def _post_transcription(
        self,
        http: httpx.AsyncClient,
        url: str,
        headers: dict[str, str],
        settings: dict[str, Any],
        wav: bytes,
        language: str | None,
        translate: bool,
        prompt: str,
    ) -> httpx.Response:
        data: dict[str, str] = {
            "model": settings["model"],
            "response_format": "verbose_json",
            "timestamp_granularities[]": "segment",
        }
        if language and not translate:
            data["language"] = language
        if prompt and not _is_distilled(str(settings["model"])):
            data["prompt"] = _prompt(prompt)
        if settings.get("vad_filter"):
            # speaches: skip what is not speech, and time what is
            # said a sentence at a time rather than a clip of up
            # to 30 seconds its VAD makes at a time.
            data["vad_filter"] = "true"
            data["without_timestamps"] = "false"
        try:
            return await http.post(
                url,
                headers=headers,
                data=data,
                files={"file": ("audio.wav", wav, "audio/wav")},
            )
        except httpx.HTTPError as e:
            raise ConnectError(Code.UNAVAILABLE, f"transcription: {e}") from e

    def _check_status(self, r: httpx.Response) -> None:
        if r.status_code != 200:
            code = {
                401: Code.UNAUTHENTICATED,
                403: Code.PERMISSION_DENIED,
                429: Code.RESOURCE_EXHAUSTED,
            }.get(r.status_code, Code.UNAVAILABLE)
            raise ConnectError(code, f"transcription: {r.status_code} {r.text[:200]}")

    async def _transcribe_clips(
        self,
        http: httpx.AsyncClient,
        url: str,
        headers: dict[str, str],
        settings: dict[str, Any],
        chunk: bytes,
        clips: list[tuple[float, float]],
        language: str | None,
        translate: bool,
        prompt: str,
    ) -> tuple[str, list[Timed]]:
        """Transcribes quiet (<0.5 VAD) clips by packing multiple clips with
        short silence gaps into single <28 s WAVs so speaches' <30 s fallback
        transcribes them in far fewer Whisper encoder passes."""
        detected = ""
        said: list[Timed] = []
        total_samples = len(chunk) // _BYTES
        gap = bytes(int(_QUIET_JOIN_GAP_S * _RATE) * _BYTES)
        gap_s = len(gap) / (_RATE * _BYTES)

        # Group clips into batches whose joined duration stays under _QUIET_JOIN_MAX_S.
        groups: list[list[tuple[int, int]]] = []
        cur: list[tuple[int, int]] = []
        cur_dur = 0.0
        for a, b in clips:
            lo = max(0, min(int(a * _RATE), total_samples))
            hi = max(lo, min(int(b * _RATE), total_samples))
            if hi <= lo:
                continue
            dur = (hi - lo) / _RATE
            added = dur if not cur else gap_s + dur
            if cur and cur_dur + added > _QUIET_JOIN_MAX_S:
                groups.append(cur)
                cur, cur_dur = [(lo, hi)], dur
            else:
                cur.append((lo, hi))
                cur_dur += added
        if cur:
            groups.append(cur)

        for group in groups:
            parts: list[bytes] = []
            layout: list[tuple[float, float, float, float]] = []
            cursor = 0.0
            for lo, hi in group:
                if parts:
                    parts.append(gap)
                    cursor += gap_s
                sub = chunk[lo * _BYTES : hi * _BYTES]
                dur = (hi - lo) / _RATE
                layout.append((cursor, cursor + dur, lo / _RATE, dur))
                parts.append(sub)
                cursor += dur
            r = await self._post_transcription(
                http, url, headers, settings, _wav(b"".join(parts)), language, translate, prompt
            )
            self._check_status(r)
            body = cast(dict[str, Any], r.json())
            detected = detected or str(body.get("language", ""))
            if len(layout) == 1:
                _, _, orig, dur = layout[0]
                said.extend(self._parse_segments(body, dur, offset_s=orig))
            else:
                for seg in self._parse_segments(body, cursor):
                    mid = (seg.start + seg.end) / 2.0
                    for bs, be, orig, dur in layout:
                        if bs - _QUIET_JOIN_GAP_S <= mid <= be + _QUIET_JOIN_GAP_S:
                            s = max(0.0, min(seg.start - bs, dur))
                            e = max(s, min(seg.end - bs, dur))
                            said.append(Timed(orig + s, orig + e, seg.text))
                            break
        return detected, said

    async def _transcribe_batched_clips(
        self,
        http: httpx.AsyncClient,
        url: str,
        headers: dict[str, str],
        settings: dict[str, Any],
        chunk: bytes,
        clips: list[tuple[float, float]],
        language: str | None,
        translate: bool,
        prompt: str,
    ) -> tuple[str, list[Timed]]:
        """Transcribes loud (>=0.5 VAD) short clips by joining up to
        _BATCH_MAX_CLIPS of them with _BATCH_GAP_S of silence between each,
        so speaches' merge_segments (30 s window) keeps every clip separate
        while BatchedInferencePipeline still decodes 8 clips in parallel."""
        if len(clips) <= 1:
            return await self._transcribe_clips(
                http, url, headers, settings, chunk, clips, language, translate, prompt
            )
        detected = ""
        said: list[Timed] = []
        total_samples = len(chunk) // _BYTES
        gap = bytes(int(_BATCH_GAP_S * _RATE) * _BYTES)
        gap_s = len(gap) / (_RATE * _BYTES)
        for batch_start in range(0, len(clips), _BATCH_MAX_CLIPS):
            batch = clips[batch_start : batch_start + _BATCH_MAX_CLIPS]
            parts: list[bytes] = []
            # (batched_start, batched_end, orig_start, clip_dur)
            layout: list[tuple[float, float, float, float]] = []
            cursor = 0.0
            for a, b in batch:
                lo = max(0, min(int(a * _RATE), total_samples))
                hi = max(lo, min(int(b * _RATE), total_samples))
                if hi <= lo:
                    continue
                if parts:
                    parts.append(gap)
                    cursor += gap_s
                sub = chunk[lo * _BYTES : hi * _BYTES]
                dur = (hi - lo) / _RATE
                layout.append((cursor, cursor + dur, lo / _RATE, dur))
                parts.append(sub)
                cursor += dur
            if not layout:
                continue
            r = await self._post_transcription(
                http, url, headers, settings, _wav(b"".join(parts)), language, translate, prompt
            )
            self._check_status(r)
            body = cast(dict[str, Any], r.json())
            detected = detected or str(body.get("language", ""))
            for seg in self._parse_segments(body, cursor):
                mid = (seg.start + seg.end) / 2.0
                for bs, be, orig, dur in layout:
                    if bs - 1.0 <= mid <= be + 1.0:
                        s = max(0.0, min(seg.start - bs, dur))
                        e = max(s, min(seg.end - bs, dur))
                        said.append(Timed(orig + s, orig + e, seg.text))
                        break
        return detected, said

    async def _openai(
        self,
        settings: dict[str, Any],
        pcm: bytes,
        language: str | None,
        translate: bool,
        prompt: str = "",
        *,
        align: bool = False,
        detect: bool = False,
        vad_pcm: bytes | None = None,
    ) -> tuple[str, list[Segment]]:
        """Transcribes with an OpenAI-compatible service, ten minutes at a
        time, asking for verbose_json's segments; speaches also takes
        vad_filter, skipping what is not speech. For speaches, sensitive
        VAD recovers quiet speech that its hardcoded 0.5 threshold drops,
        and distilled models (such as kotoba-whisper) are fed short
        (<=12 s) clips without a prompt so they do not truncate after
        pauses. Segments Whisper doubts are left out; when align, those
        left are timed by their words and split into sentences, once the
        aligner is downloaded."""
        base = str(settings["base_url"]).rstrip("/")
        url = base + ("/audio/translations" if translate else "/audio/transcriptions")
        headers = (
            {"Authorization": f"Bearer {settings['api_key']}"} if settings.get("api_key") else {}
        )
        distilled = _is_distilled(str(settings["model"]))
        use_vad_split = bool(settings.get("vad_filter")) and not translate and not detect
        detected = ""
        out: list[Segment] = []
        async with self._cloud() as http:
            for offset in range(0, max(len(pcm), 1), _CHUNK):
                start = offset / (_RATE * _BYTES)
                chunk = pcm[offset : offset + _CHUNK]
                chunk_dur = len(chunk) / (_RATE * _BYTES)
                wav = _wav(chunk)
                vad_wav = (
                    _wav(vad_pcm[offset : offset + _CHUNK])
                    if vad_pcm is not None and len(vad_pcm) == len(pcm)
                    else wav
                )
                said: list[Timed] = []
                used_distilled_clips = False

                if use_vad_split and distilled:
                    loud = await self._vad_timestamps(
                        base,
                        vad_wav,
                        threshold=0.5,
                        min_silence_ms=_SENSITIVE_MIN_SILENCE_MS,
                        max_speech_s=_DISTILLED_MAX_SPEECH_S,
                        speech_pad_ms=_SENSITIVE_SPEECH_PAD_MS,
                    )
                    sens = await self._vad_timestamps(
                        base,
                        vad_wav,
                        threshold=_SENSITIVE_VAD_THRESHOLD,
                        neg_threshold=_SENSITIVE_VAD_NEG_THRESHOLD,
                        min_silence_ms=_SENSITIVE_MIN_SILENCE_MS,
                        max_speech_s=_DISTILLED_MAX_SPEECH_S,
                        speech_pad_ms=_SENSITIVE_SPEECH_PAD_MS,
                    )
                    if loud is not None and sens is not None:
                        used_distilled_clips = True
                        packed_loud = _pack_spans(
                            loud,
                            max_len=float(_DISTILLED_MAX_SPEECH_S),
                            max_gap=_PACK_LOUD_GAP,
                        )
                        quiet = _pack_spans(
                            _uncovered_spans(sens, loud, max_len=float(_DISTILLED_MAX_SPEECH_S)),
                            max_len=float(_DISTILLED_MAX_SPEECH_S),
                            max_gap=_PACK_QUIET_GAP,
                            avoid=loud,
                        )
                        if packed_loud:
                            d, loud_said = await self._transcribe_batched_clips(
                                http,
                                url,
                                headers,
                                settings,
                                chunk,
                                packed_loud,
                                language,
                                translate,
                                prompt,
                            )
                            detected = detected or d
                            said.extend(loud_said)
                        if quiet:
                            d, quiet_said = await self._transcribe_clips(
                                http,
                                url,
                                headers,
                                settings,
                                chunk,
                                quiet,
                                language,
                                translate,
                                prompt,
                            )
                            detected = detected or d
                            said.extend(quiet_said)
                        said.sort(key=lambda t: (t.start, t.end))

                if not used_distilled_clips:
                    r = await self._post_transcription(
                        http, url, headers, settings, wav, language, translate, prompt
                    )
                    silent_chunk = False
                    if (
                        r.status_code == 500
                        and settings.get("vad_filter")
                        and await self._silent(base, wav)
                    ):
                        # speaches fails on audio of 30 seconds or more in
                        # which its 0.5 VAD finds no speech.
                        silent_chunk = True
                    else:
                        self._check_status(r)
                        body = cast(dict[str, Any], r.json())
                        detected = detected or str(body.get("language", ""))
                        said = self._parse_segments(body, chunk_dur)

                    if use_vad_split:
                        sens = await self._vad_timestamps(
                            base,
                            vad_wav,
                            threshold=_SENSITIVE_VAD_THRESHOLD,
                            neg_threshold=_SENSITIVE_VAD_NEG_THRESHOLD,
                            min_silence_ms=_SENSITIVE_MIN_SILENCE_MS,
                            max_speech_s=_STANDARD_MAX_SPEECH_S,
                            speech_pad_ms=_SENSITIVE_SPEECH_PAD_MS,
                        )
                        if sens:
                            covered: list[tuple[float, float]] | None = (
                                []
                                if silent_chunk
                                else await self._vad_timestamps(
                                    base,
                                    vad_wav,
                                    threshold=0.5,
                                    min_silence_ms=160,
                                    max_speech_s=30,
                                    speech_pad_ms=400,
                                )
                            )
                            if covered is not None:
                                already = [(t.start, t.end) for t in said]
                                quiet = _pack_spans(
                                    _uncovered_spans(
                                        sens,
                                        covered + already,
                                        max_len=float(_STANDARD_MAX_SPEECH_S),
                                    ),
                                    max_len=float(_STANDARD_MAX_SPEECH_S),
                                    max_gap=_PACK_QUIET_GAP,
                                    avoid=covered,
                                )
                                if quiet:
                                    d, extra = await self._transcribe_clips(
                                        http,
                                        url,
                                        headers,
                                        settings,
                                        chunk,
                                        quiet,
                                        language,
                                        translate,
                                        prompt,
                                    )
                                    detected = detected or d
                                    said.extend(extra)
                                    said.sort(key=lambda t: (t.start, t.end))

                if align and said:
                    said = await self._align(chunk, said, language or tag_of(detected))
                out.extend(
                    Segment(
                        start + t.start,
                        start + t.end,
                        t.text,
                        tuple(TimedWord(start + w.start, start + w.end, w.text) for w in t.words),
                    )
                    for t in said
                )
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

    async def _separate_vocals(self, pcm: bytes) -> bytes:
        """Runs optional MDX-Net vocal separation on pcm, downloading the
        model on demand if missing and falling back to raw pcm on any error."""
        sep = self._models.vocal_separator
        if not await asyncio.to_thread(sep.ready):
            try:
                await self._models.download([VOCAL_SEPARATOR])
            except Exception as e:
                logger.warning(f"downloading vocal separator failed, using raw audio: {e!r}")
                return pcm
        if self._vocal_release is not None:
            self._vocal_release.cancel()
        try:
            return await asyncio.to_thread(sep.separate, pcm)
        except Exception as e:
            logger.warning(f"vocal separation failed, using raw audio: {e!r}")
            return pcm
        finally:
            loop = asyncio.get_running_loop()
            self._vocal_release = loop.call_later(
                _ALIGNER_IDLE, lambda: loop.run_in_executor(None, sep.release)
            )
