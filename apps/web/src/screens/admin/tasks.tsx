// The settings' Tasks (docs/clients.md §6.3.7): the server's recurring
// tasks, its own and its plugins', with how often they run, how their
// last run went and when they run next, to run now; and the jobs of its
// queue, filtered by state.
import { durationMs, timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { errorMessage, type ServerEntry, useJobs, useRunTask, useTasks } from "@mavio/client-ts";
import { type Job, JobState, type Task } from "@mavio/proto/mavio/system/v1/task_pb";
import { useState } from "react";

import { jobKind, locale, t, taskDescription, taskName } from "../../i18n.ts";
import { Button, Group, Row } from "../../ui.tsx";
import { Select } from "../../controls/select.tsx";
import { fromNow, lengthOf, Page, useChoice } from "./common.tsx";

const states: Record<JobState, { color: string; title: () => string }> = {
  [JobState.UNSPECIFIED]: { color: "var(--color-text-tertiary)", title: () => "" },
  [JobState.PENDING]: { color: "var(--color-text-tertiary)", title: () => t("tasks.pending") },
  [JobState.RUNNING]: { color: "#007AFF", title: () => t("tasks.running") },
  [JobState.SUCCEEDED]: { color: "#34C759", title: () => t("tasks.succeeded") },
  [JobState.FAILED]: { color: "#FF3B30", title: () => t("tasks.failed") },
  [JobState.CANCELED]: { color: "var(--color-text-tertiary)", title: () => t("tasks.canceled") },
};

const ago = (ts?: Timestamp) => (ts ? fromNow(timestampDate(ts)) : undefined);

/** The section of the server chosen in the settings. */
export function TasksSection({ server }: { server: ServerEntry }) {
  const tasks = useTasks(server);
  const byName = (a: Task, b: Task) => taskName(a).localeCompare(taskName(b), locale);
  const own = (tasks.data ?? []).filter((x) => !x.pluginId).sort(byName);
  const plugins = (tasks.data ?? []).filter((x) => x.pluginId).sort(byName);
  return (
    <Page title={t("settings.tasks")} message={t("tasks.message")}>
      {tasks.isError && <p className="type-callout text-danger">{errorMessage(tasks.error)}</p>}
      {own.length > 0 && <TaskGroup server={server} title={t("tasks.server")} tasks={own} />}
      {plugins.length > 0 && <TaskGroup server={server} title={t("settings.plugins")} tasks={plugins} />}
      <Jobs server={server} />
    </Page>
  );
}

function TaskGroup({ server, title, tasks }: { server: ServerEntry; title: string; tasks: Task[] }) {
  const run = useRunTask(server);
  // A notice of running a task, shown until its next run finishes.
  const [notices, setNotices] = useState<Record<string, { text: string; run?: string }>>({});
  const runOf = (task: Task) => task.lastRun?.id;
  return (
    <Group title={title}>
      {tasks.map((task) => {
        const last = task.lastRun;
        // A running task tells what it is doing, untranslated, and a run
        // that succeeded what it did.
        const status = task.running
          ? [t("tasks.runningNow"), task.progress > 0 && `${Math.round(task.progress * 100)}%`, task.status].filter(Boolean).join(" · ")
          : last
            ? `${states[last.state].title()} ${ago(last.finishTime ?? last.runTime) ?? ""}`.trim()
            : t("tasks.neverRun");
        // A run overdue, waiting for the queue, runs now rather than ago.
        const next =
          task.nextRunTime && !task.running
            ? t("tasks.next", { when: fromNow(new Date(Math.max(timestampDate(task.nextRunTime).getTime(), Date.now()))) })
            : undefined;
        const every = task.interval ? t("tasks.every", { length: lengthOf(durationMs(task.interval)) }) : t("tasks.onDemand");
        const busy = run.isPending && run.variables === task.id;
        const notice = notices[task.id]?.run === runOf(task) ? notices[task.id]?.text : undefined;
        return (
          <div key={task.id} className="flex min-h-13 flex-wrap items-center gap-3 px-4 py-2.5">
            <div className="min-w-0 flex-1 basis-60">
              <div className="type-body">{taskName(task)}</div>
              {task.description && <div className="type-footnote text-text-secondary">{taskDescription(task)}</div>}
              <div className="mt-0.5 flex flex-wrap items-center gap-x-2 type-footnote text-text-secondary">
                <span className="inline-flex items-center gap-1.5">
                  <span
                    className={`size-2 rounded-full ${task.running ? "animate-pulse" : ""}`}
                    style={{ background: task.running ? states[JobState.RUNNING].color : last ? states[last.state].color : "var(--color-fill)" }}
                  />
                  {task.running ? status : (notice ?? status)}
                </span>
                <span>· {every}</span>
                {next && <span>· {next}</span>}
              </div>
              {last?.state === JobState.FAILED && last.lastError && !task.running && (
                <div className="mt-0.5 type-footnote break-words text-danger">{last.lastError}</div>
              )}
              {last?.state === JobState.SUCCEEDED && last.result && !task.running && (
                <div className="mt-0.5 type-footnote break-words text-text-secondary">{last.result}</div>
              )}
            </div>
            <Button
              variant="secondary"
              disabled={busy || task.running}
              onClick={() =>
                run.mutate(task.id, {
                  onSuccess: (r) =>
                    setNotices((n) => ({ ...n, [task.id]: { text: r.enqueued ? t("tasks.queued") : t("tasks.alreadyQueued"), run: runOf(task) } })),
                  onError: (e) => setNotices((n) => ({ ...n, [task.id]: { text: errorMessage(e), run: runOf(task) } })),
                })
              }
            >
              {busy ? "…" : t("tasks.run")}
            </Button>
          </div>
        );
      })}
    </Group>
  );
}

const filters: { value: string; states: JobState[]; title: () => string }[] = [
  { value: "all", states: [], title: () => t("tasks.jobsAll") },
  { value: "active", states: [JobState.PENDING, JobState.RUNNING], title: () => t("tasks.jobsActive") },
  { value: "failed", states: [JobState.FAILED], title: () => t("tasks.jobsFailed") },
  { value: "succeeded", states: [JobState.SUCCEEDED], title: () => t("tasks.jobsSucceeded") },
];

function Jobs({ server }: { server: ServerEntry }) {
  const [filter, setFilter] = useChoice("filter", filters.map((f) => f.value));
  const [limit, setLimit] = useState(50);
  const jobs = useJobs(server, filters.find((f) => f.value === filter)?.states ?? [], limit);
  const list = jobs.data?.jobs ?? [];
  return (
    <Group
      title={
        <span className="flex items-center justify-between gap-3">
          {t("tasks.jobs")}
          <Select
            value={filter}
            label={t("tasks.jobsShown")}
            options={filters.map((f) => ({ value: f.value, label: f.title() }))}
            onChange={setFilter}
          />
        </span>
      }
      footer={t("tasks.jobsFooter")}
    >
      {list.map((j) => (
        <JobRow key={j.id} job={j} />
      ))}
      {jobs.isSuccess && list.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("tasks.noJobs")}</p>}
      {jobs.isError && <p className="px-4 py-3 type-callout text-danger">{errorMessage(jobs.error)}</p>}
      {(jobs.data?.total ?? 0) > list.length && (
        <button type="button" className="min-h-11 px-4 text-left type-body text-accent-text hover:tint" onClick={() => setLimit(limit + 100)}>
          {t("tasks.showMore")}
        </button>
      )}
    </Group>
  );
}

function JobRow({ job: j }: { job: Job }) {
  const s = states[j.state];
  const when =
    j.state === JobState.PENDING
      ? j.runTime && t("tasks.runs", { when: ago(j.runTime) ?? "" })
      : j.finishTime
        ? ago(j.finishTime)
        : ago(j.runTime ?? j.createTime);
  return (
    <Row
      label={<span className="break-all">{jobKind(j.kind)}</span>}
      detail={
        <span className="flex flex-wrap gap-x-2 whitespace-normal">
          <span className="inline-flex items-center gap-1.5">
            <span className="size-2 rounded-full" style={{ background: s.color }} />
            {s.title()}
          </span>
          {j.state === JobState.RUNNING && j.progress > 0 && <span>· {Math.floor(j.progress * 100)}%</span>}
          {j.status && <span className="break-words">· {j.status}</span>}
          {when && <span>· {when}</span>}
          {j.attempts > 1 && <span>· {t("tasks.attempts", { attempts: j.attempts, max: j.maxAttempts })}</span>}
          {j.lastError && <span className="basis-full break-words text-danger">{j.lastError}</span>}
          {j.state === JobState.SUCCEEDED && j.result && <span className="basis-full break-words">{j.result}</span>}
        </span>
      }
    />
  );
}
