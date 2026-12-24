// The settings' Subtitles › Transcriptions (docs/clients.md §6.3.12): the
// transcriptions asked for by hand, most recently asked for first, and a
// transcription's job, its steps as its attempts left them (the audio
// read segment by segment, the language spoken, the transcription, the
// subtitle saved), how long the running one likely still takes, the lines
// transcribed so far, and the translations it queued; one that runs is
// canceled, and one that failed is retried, resuming with what it left.
import { durationMs, timestampDate, timestampMs, type Timestamp } from "@bufbuild/protobuf/wkt";
import {
  errorMessage,
  isNotFound,
  type ServerEntry,
  useCancelSubtitleTranscription,
  useRetrySubtitleTranscription,
  useSubtitleTranscription,
  useSubtitleTranscriptions,
} from "@mavio/client-ts";
import {
  SubtitleJobState,
  type SubtitleLanguageSpec,
  type SubtitleTranscription,
  type SubtitleTranscriptionStep,
  SubtitleTranscriptionStepKind,
  SubtitleTranscriptionStepState,
} from "@mavio/proto/mavio/acquisition/v1/subtitle_pb";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";

import { t } from "../../i18n.ts";
import { Button, Group, Row, Spinner } from "../../ui.tsx";
import type { SettingsSearch } from "../settings.tsx";
import { BackLink, fromNow, lengthOf, Page, PageLink } from "./common.tsx";
import { languageName } from "./subtitles.tsx";

const jobStates: Record<SubtitleJobState, { color: string; title: () => string }> = {
  [SubtitleJobState.UNSPECIFIED]: { color: "var(--color-text-tertiary)", title: () => t("subtitles.cleared") },
  [SubtitleJobState.PENDING]: { color: "var(--color-text-tertiary)", title: () => t("tasks.pending") },
  [SubtitleJobState.RUNNING]: { color: "#007AFF", title: () => t("tasks.running") },
  [SubtitleJobState.SUCCEEDED]: { color: "#34C759", title: () => t("tasks.succeeded") },
  [SubtitleJobState.FAILED]: { color: "#FF3B30", title: () => t("tasks.failed") },
  [SubtitleJobState.CANCELED]: { color: "var(--color-text-tertiary)", title: () => t("tasks.canceled") },
};

const stepStates: Record<SubtitleTranscriptionStepState, { color: string; title: () => string }> = {
  [SubtitleTranscriptionStepState.UNSPECIFIED]: { color: "var(--color-fill)", title: () => "" },
  [SubtitleTranscriptionStepState.PENDING]: { color: "var(--color-fill)", title: () => t("tasks.pending") },
  [SubtitleTranscriptionStepState.RUNNING]: { color: "#007AFF", title: () => t("tasks.running") },
  [SubtitleTranscriptionStepState.DONE]: { color: "#34C759", title: () => t("subtitles.stepDone") },
  [SubtitleTranscriptionStepState.FAILED]: { color: "#FF3B30", title: () => t("tasks.failed") },
};

const ago = (ts?: Timestamp) => (ts ? fromNow(timestampDate(ts)) : undefined);

function Dot({ color }: { color: string }) {
  return <span className="size-2 shrink-0 rounded-full" style={{ background: color }} />;
}

function State({ state }: { state: SubtitleJobState }) {
  const s = jobStates[state];
  return (
    <span className="inline-flex items-center gap-1.5">
      <Dot color={s.color} />
      {s.title()}
    </span>
  );
}

/** The step a transcription is on, or stopped in: the first not done. */
function current(tr: SubtitleTranscription): [string, SubtitleTranscriptionStep] | undefined {
  const steps: [string, SubtitleTranscriptionStep | undefined][] = [
    [t("subtitles.stepAudio"), tr.audio],
    [t("subtitles.stepLanguage"), tr.language],
    [t("subtitles.stepTranscribe"), tr.transcribe],
    [t("subtitles.stepProofread"), tr.proofread],
    [t("subtitles.stepSave"), tr.save],
  ];
  for (const [name, s] of steps) {
    if (s && s.state !== SubtitleTranscriptionStepState.DONE && s.state !== SubtitleTranscriptionStepState.PENDING) return [name, s];
  }
  return undefined;
}

function segments(s: SubtitleTranscriptionStep) {
  return s.total > 0 ? t("subtitles.segments", { done: s.done, total: s.total }) : t("subtitles.segmentsRead", { done: s.done });
}

/** How much of the audio was transcribed, when it is told. */
function transcribed(s: SubtitleTranscriptionStep | undefined) {
  return s && s.total > 0 ? t("subtitles.segmentsTranscribed", { done: s.done, total: s.total }) : undefined;
}

/** How long a running step likely still takes, from how long its segments so far took; undefined until it can tell. */
function timeLeft(s: SubtitleTranscriptionStep | undefined, now: number) {
  if (!s || s.state !== SubtitleTranscriptionStepState.RUNNING || !s.startTime || s.total <= 0 || s.done <= 0 || s.done >= s.total) return undefined;
  const per = (now - timestampMs(s.startTime)) / s.done;
  return t("subtitles.timeLeft", { length: lengthOf(per * (s.total - s.done)) });
}

/** A time in a video, as h:mm:ss. */
function clock(ms: number) {
  const sec = Math.floor(ms / 1000);
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${h}:${pad(m)}:${pad(sec % 60)}`;
}

/** How many of the last lines transcribed are shown. */
const previewLines = 30;

/** The list of transcriptions asked for by hand. */
export function TranscriptionsPage({ server }: { server: ServerEntry }) {
  const [limit, setLimit] = useState(50);
  const list = useSubtitleTranscriptions(server, limit);
  const items = list.data?.transcriptions ?? [];
  return (
    <Page
      title={t("subtitles.transcriptions")}
      message={t("subtitles.transcriptionsDetail")}
      back={<BackLink section="subtitles" label={t("settings.subtitles")} />}
    >
      <Group footer={t("subtitles.transcriptionsFooter")}>
        {items.map((tr) => {
          const step = tr.state === SubtitleJobState.RUNNING || tr.state === SubtitleJobState.FAILED ? current(tr) : undefined;
          const when = tr.finishTime ? ago(tr.finishTime) : ago(tr.createTime);
          return (
            <PageLink
              key={tr.jobId}
              search={{ subtitles: "transcription", id: tr.jobId }}
              icon="subtitles"
              color={jobStates[tr.state].color}
              label={tr.itemName || t("subtitles.itemGone")}
              detail={
                <span className="flex flex-wrap gap-x-2">
                  <State state={tr.state} />
                  {step && (
                    <span>
                      · {step[0]}
                      {step[1] === tr.audio && step[1].done > 0 && ` (${segments(step[1])})`}
                      {step[1] === tr.transcribe && transcribed(step[1]) && ` (${transcribed(step[1])})`}
                      {step[1] === tr.proofread && step[1].total > 0 && ` (${step[1].done}/${step[1].total})`}
                    </span>
                  )}
                  {tr.translateTo.length > 0 && <span>· → {tr.translateTo.map((l) => languageName(l.language)).join(", ")}</span>}
                  {when && <span>· {when}</span>}
                  {tr.state === SubtitleJobState.FAILED && tr.error && <span className="basis-full truncate text-danger">{tr.error}</span>}
                </span>
              }
            />
          );
        })}
        {list.isSuccess && items.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("subtitles.noTranscriptions")}</p>}
        {list.isPending && (
          <div className="flex justify-center px-4 py-3">
            <Spinner size={20} />
          </div>
        )}
        {list.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(list.error)}</p>}
        {(list.data?.total ?? 0) > items.length && (
          <button type="button" className="min-h-11 px-4 text-left type-body text-accent-text hover:tint" onClick={() => setLimit(Math.min(100, limit + 50))}>
            {t("tasks.showMore")}
          </button>
        )}
      </Group>
    </Page>
  );
}

/** A transcription asked for by hand: its job, steps and translations. */
export function TranscriptionPage({ server, id }: { server: ServerEntry; id: string }) {
  const tr = useSubtitleTranscription(server, id);
  const retry = useRetrySubtitleTranscription(server);
  const cancel = useCancelSubtitleTranscription(server);
  const [confirming, setConfirming] = useState(false);
  const navigate = useNavigate();
  const search = useSearch({ strict: false }) as SettingsSearch;
  const back = <BackLink section="subtitles" label={t("subtitles.transcriptions")} search={{ subtitles: "transcriptions" }} />;
  if (tr.isError) {
    return (
      <Page title={t("subtitles.transcription")} back={back}>
        <p className="type-callout text-danger">{isNotFound(tr.error) ? t("subtitles.transcriptionGone") : errorMessage(tr.error)}</p>
      </Page>
    );
  }
  const x = tr.data;
  if (!x) {
    return (
      <Page title={t("subtitles.transcription")} back={back}>
        <div className="flex justify-center py-6">
          <Spinner size={24} />
        </div>
      </Page>
    );
  }
  const running = x.state === SubtitleJobState.PENDING || x.state === SubtitleJobState.RUNNING;
  const failed = x.state === SubtitleJobState.FAILED || x.state === SubtitleJobState.CANCELED;
  const now = Date.now();
  const onRetry = (from?: SubtitleTranscriptionStepKind) =>
    retry.mutate({ jobId: x.jobId, from }, {
      onSuccess: (jobId) => void navigate({ to: "/settings/$section", params: { section: "subtitles" }, search: { server: search.server, subtitles: "transcription", id: jobId } }),
    });
  return (
    <Page
      title={x.itemName || t("subtitles.itemGone")}
      documentTitle={t("subtitles.transcription")}
      back={back}
      actions={
        failed || x.state === SubtitleJobState.SUCCEEDED ? (
          <Button variant={failed ? "primary" : "secondary"} disabled={retry.isPending} onClick={() => onRetry()}>
            {retry.isPending ? "…" : t(failed ? "subtitles.retry" : "subtitles.transcribeAgain")}
          </Button>
        ) : (
          running &&
          !confirming && (
            <Button variant="secondary" disabled={cancel.isPending} onClick={() => setConfirming(true)}>
              {cancel.isPending ? "…" : t("subtitles.cancelTranscription")}
            </Button>
          )
        )
      }
    >
      {confirming && running && (
        <div className="flex flex-wrap items-center gap-2">
          <p className="type-callout">{t("subtitles.cancelConfirm")}</p>
          <Button
            disabled={cancel.isPending}
            onClick={() => cancel.mutate(x.jobId, { onSettled: () => setConfirming(false) })}
          >
            {cancel.isPending ? "…" : t("subtitles.cancelTranscription")}
          </Button>
          <Button variant="plain" onClick={() => setConfirming(false)}>
            {t("subtitles.keepTranscribing")}
          </Button>
        </div>
      )}
      {retry.isError && <p className="type-callout break-words text-danger">{errorMessage(retry.error)}</p>}
      {cancel.isError && <p className="type-callout break-words text-danger">{errorMessage(cancel.error)}</p>}
      <Group title={t("subtitles.job")}>
        <Row label={t("subtitles.state")} detail={<State state={x.state} />} />
        {x.createTime && <Row label={t("subtitles.asked")} detail={ago(x.createTime)} />}
        {x.maxAttempts > 0 && <Row label={t("subtitles.attempts")} detail={`${x.attempts} / ${x.maxAttempts}`} />}
        {x.state === SubtitleJobState.PENDING && x.runTime && <Row label={t("tasks.pending")} detail={t("tasks.runs", { when: ago(x.runTime) ?? "" })} />}
        <Row label={t("subtitles.transcriberUsed")} detail={x.transcriberName || x.transcribe?.detail || x.transcriber || t("subtitles.transcriberAuto")} />
        {x.error && x.state !== SubtitleJobState.SUCCEEDED && (
          <Row label={t("subtitles.error")} wrap detail={<span className="text-danger">{x.error}</span>} />
        )}
      </Group>
      <Group title={t("subtitles.steps")}>
        <Step
          name={t("subtitles.stepAudio")}
          step={x.audio}
          retry={failed && { pending: retry.isPending, onClick: () => onRetry(SubtitleTranscriptionStepKind.AUDIO) }}
          detail={[x.audio && x.audio.done > 0 ? segments(x.audio) : undefined, timeLeft(x.audio, now)].filter(Boolean).join(" · ") || undefined}
        />
        <Step
          name={t("subtitles.stepLanguage")}
          step={x.language}
          retry={failed && { pending: retry.isPending, onClick: () => onRetry(SubtitleTranscriptionStepKind.LANGUAGE) }}
          detail={x.language?.detail ? languageName(x.language.detail) : undefined} />
        <Step
          name={t("subtitles.stepTranscribe")}
          step={x.transcribe}
          retry={failed && { pending: retry.isPending, onClick: () => onRetry(SubtitleTranscriptionStepKind.TRANSCRIBE) }}
          detail={
            [transcribed(x.transcribe), x.transcribe?.detail && (x.transcriberName || x.transcribe.detail), timeLeft(x.transcribe, now)].filter(Boolean).join(" · ") ||
            undefined
          }
        />
        <Step
          name={t("subtitles.stepProofread")}
          step={x.proofread}
          detail={
            [x.proofread && x.proofread.total > 0 ? `${x.proofread.done}/${x.proofread.total}` : undefined, x.proofread?.detail || undefined, timeLeft(x.proofread, now)]
              .filter(Boolean)
              .join(" · ") || undefined
          }
        />
        <Step
          name={t("subtitles.stepSave")}
          step={x.save}
          retry={failed && { pending: retry.isPending, onClick: () => onRetry(SubtitleTranscriptionStepKind.SAVE) }}
          detail={x.save?.detail && <span className="break-all">{x.save.detail}</span>} />
      </Group>
      {x.cues.length > 0 && (
        <Group title={t("subtitles.preview")} footer={t("subtitles.previewFooter")}>
          <div className="flex max-h-96 flex-col gap-1.5 overflow-y-auto px-4 py-3">
            {x.cues.slice(-previewLines).map((c, i) => (
              <p key={i} className="flex gap-3 type-callout">
                <span className="shrink-0 font-mono text-text-tertiary tabular-nums">{c.start ? clock(durationMs(c.start)) : ""}</span>
                <span className="whitespace-pre-line">{c.text}</span>
              </p>
            ))}
          </div>
        </Group>
      )}
      <Group title={t("subtitles.translationsOf")}>
        {x.translations.map((tt, i) => (
          <Row
            key={tt.jobId || i}
            label={language(tt.language)}
            wrap
            detail={
              <span className="flex flex-wrap gap-x-2">
                <State state={tt.state} />
                {tt.error && <span className="basis-full break-words text-danger">{tt.error}</span>}
              </span>
            }
          />
        ))}
        {x.translations.length === 0 && x.translateTo.length > 0 && x.state !== SubtitleJobState.SUCCEEDED && (
          <p className="px-4 py-3 type-callout text-text-secondary">
            {x.translateTo.map((l) => language(l)).join(", ")}
          </p>
        )}
        {x.translations.length === 0 && x.translateTo.length === 0 && (
          <p className="px-4 py-3 type-callout text-text-secondary">{t("subtitles.noTranslations")}</p>
        )}
      </Group>
    </Page>
  );
}

function language(l?: SubtitleLanguageSpec) {
  return l ? languageName(l.language) : "";
}

/**
 * A step of a transcription. A failed one's steps that started offer to
 * retry from them, a button shown while the pointer is over the step, or
 * once it is touched.
 */
function Step({
  name,
  step,
  detail,
  retry,
}: {
  name: string;
  step?: SubtitleTranscriptionStep;
  detail?: ReactNode;
  retry?: false | { pending: boolean; onClick: () => void };
}) {
  const [touched, setTouched] = useState(false);
  const state = step?.state ?? SubtitleTranscriptionStepState.PENDING;
  const s = stepStates[state];
  const took =
    step?.startTime && step.finishTime ? t("subtitles.took", { length: lengthOf(timestampMs(step.finishTime) - timestampMs(step.startTime)) }) : undefined;
  const offered = retry && state !== SubtitleTranscriptionStepState.PENDING;
  return (
    <div className="group" onPointerDown={(e) => offered && e.pointerType !== "mouse" && setTouched(true)}>
      <Row
        leading={<Dot color={s.color} />}
        label={name}
        wrap
        detail={
          <span className="flex flex-wrap gap-x-2">
            {state !== SubtitleTranscriptionStepState.DONE && <span>{s.title()}</span>}
            {detail && <span>{detail}</span>}
            {took && <span>· {took}</span>}
          </span>
        }
      >
        {offered && (
          <Button
            variant="secondary"
            disabled={retry.pending}
            onClick={retry.onClick}
            className={`${touched ? "" : "pointer-events-none opacity-0"} group-hover:pointer-events-auto group-hover:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100`}
          >
            {t("subtitles.retryFrom")}
          </Button>
        )}
      </Row>
    </div>
  );
}
