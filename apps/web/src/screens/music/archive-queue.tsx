// Live background Music Archival queue (P0/P2): displays music.archive job
// states (pending / running / done / failed), error details, and one-click retry.
import { type ServerEntry, useArchiveJobs, useRetryArchiveJob } from "@mavio/client-ts";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { Button } from "../../ui.tsx";

export function ArchiveQueuePanel({
  server,
  compact = false,
}: {
  server: ServerEntry | undefined;
  compact?: boolean;
}) {
  const jobsQuery = useArchiveJobs(server, compact ? 8 : 25, !!server);
  const retryMut = useRetryArchiveJob(server);
  const jobs = jobsQuery.data ?? [];

  if (jobs.length === 0) return null;

  const stateLabel = (state: string) => {
    switch (state) {
      case "pending":
        return { text: t("music.archiveStatePending"), cls: "bg-fill text-text-secondary" };
      case "running":
        return { text: t("music.archiveStateRunning"), cls: "bg-accent/15 text-accent-text" };
      case "done":
      case "completed":
      case "succeeded":
        return { text: t("music.archiveStateDone"), cls: "bg-success/15 text-success" };
      default:
        return { text: t("music.archiveStateFailed"), cls: "bg-danger/15 text-danger" };
    }
  };

  return (
    <section className="flex flex-col gap-2.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Icon name="downloads" size={16} className="text-accent-text" />
          <h2 className="type-title3">{t("music.archiveQueue")}</h2>
          <span className="rounded-full bg-fill px-2 py-0.5 type-caption text-text-secondary tabular-nums">
            {jobs.length}
          </span>
        </div>
      </div>

      <div className="divide-y divide-border/50 overflow-hidden rounded-2xl border border-border/80 bg-surface">
        {jobs.map((job) => {
          const badge = stateLabel(job.state);
          const isFailed = job.state === "failed";
          return (
            <div key={job.jobId} className="flex items-center gap-3 px-3.5 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate type-callout font-semibold">{job.title || job.itemId}</span>
                  <span className={`shrink-0 rounded-full px-2 py-0.5 text-[10.5px] font-semibold ${badge.cls}`}>
                    {badge.text}
                  </span>
                </div>
                <div className="truncate type-footnote text-text-secondary">
                  {[job.artist, job.album].filter(Boolean).join(" · ")}
                </div>
                {isFailed && job.lastError && (
                  <div className="mt-0.5 line-clamp-1 type-caption text-danger">{job.lastError}</div>
                )}
              </div>
              {isFailed && (
                <Button
                  variant="secondary"
                  disabled={retryMut.isPending}
                  onClick={() => retryMut.mutate(job.jobId)}
                >
                  {t("music.archiveRetry")}
                </Button>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
