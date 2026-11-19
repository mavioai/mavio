// The Libraries settings' metadata review (docs/clients.md §6.3.33): what
// refreshes could not settle — values the sources disagree on, words that
// map to no genre, and names that may be several people or studios —
// each with its item, field, value and sources, accepted, as one of its
// matches where it has them, or rejected in place.
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { errorMessage, type ServerEntry, useCandidates, useReviewCandidate } from "@mavio/client-ts";
import { MetadataField } from "@mavio/proto/mavio/library/v1/item_pb";
import { CandidateStatus, type MetadataCandidate } from "@mavio/proto/mavio/library/v1/review_pb";
import { Link } from "@tanstack/react-router";
import { useState } from "react";

import { t } from "../../i18n.ts";
import { Button, Group, Loading } from "../../ui.tsx";
import { Select } from "../../controls/select.tsx";
import { BackLink, fromNow, Page, useChoice } from "./common.tsx";

const fields: Partial<Record<MetadataField, () => string>> = {
  [MetadataField.CAST]: () => t("metadata.cast"),
  [MetadataField.GENRES]: () => t("metadata.genres"),
  [MetadataField.STUDIOS]: () => t("metadata.studios"),
  [MetadataField.TAGS]: () => t("metadata.tags"),
  [MetadataField.NAME]: () => t("metadata.lockName"),
  [MetadataField.OVERVIEW]: () => t("metadata.overview"),
  [MetadataField.OFFICIAL_RATING]: () => t("metadata.officialRating"),
};

const statuses = [CandidateStatus.PENDING, CandidateStatus.ACCEPTED, CandidateStatus.REJECTED] as const;

/** The page of the metadata candidates of a status, pending first. */
export function MetadataReviewPage({ server }: { server: ServerEntry }) {
  const [status, setStatus] = useChoice<CandidateStatus>("filter", statuses);
  const list = useCandidates(server, status);
  const candidates = list.data?.candidates ?? [];
  return (
    <Page title={t("review.title")} message={t("review.message")} back={<BackLink section="libraries" label={t("settings.libraries")} />}>
      <div>
        <Select
          value={String(status)}
          label={t("review.status")}
          options={[
            { value: String(CandidateStatus.PENDING), label: t("review.pending") },
            { value: String(CandidateStatus.ACCEPTED), label: t("review.accepted") },
            { value: String(CandidateStatus.REJECTED), label: t("review.rejected") },
          ]}
          onChange={(v) => setStatus(Number(v) as CandidateStatus)}
        />
      </div>
      {list.isPending && <Loading />}
      <Group footer={list.isSuccess && (list.data.total ?? 0) > 0 ? t("review.count", { count: list.data.total }) : undefined}>
        {candidates.map((c) => (
          <CandidateRow key={c.id} server={server} candidate={c} />
        ))}
        {list.isSuccess && candidates.length === 0 && <p className="px-4 py-3 type-callout text-text-secondary">{t("review.empty")}</p>}
        {list.isError && <p className="px-4 py-3 type-callout break-words text-danger">{errorMessage(list.error)}</p>}
      </Group>
    </Page>
  );
}

/** A candidate: its item, field and value, where it came from, and accepting or rejecting it while pending. */
function CandidateRow({ server, candidate: c }: { server: ServerEntry; candidate: MetadataCandidate }) {
  const review = useReviewCandidate(server);
  const [match, setMatch] = useState(c.matches[0] ?? "");
  const made = c.createTime && timestampDate(c.createTime);
  const person = c.field === MetadataField.CAST;
  const detail = [fields[c.field]?.(), c.sources.length > 0 && t("review.from", { sources: c.sources.join(", ") }), made && fromNow(made)].filter(Boolean);
  return (
    <div className="flex min-h-13 flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="type-body break-words">
          <Link to="/s/$serverId/item/$itemId" params={{ serverId: server.id, itemId: c.itemId }} className="font-semibold hover:underline">
            {c.itemName || c.itemId}
          </Link>
          {": "}
          {c.value}
        </div>
        <div className="type-footnote break-words text-text-secondary">{detail.join(" · ")}</div>
        {c.reason && <div className="type-footnote break-words text-text-secondary">{c.reason}</div>}
        {c.matches.length > 0 && c.status === CandidateStatus.PENDING && (
          <div className="flex flex-wrap items-center gap-2 pt-1 type-footnote text-text-secondary">
            {t("review.matches")}
            {c.matches.map((id, i) =>
              person ? (
                <Link key={id} to="/s/$serverId/person/$personId" params={{ serverId: server.id, personId: id }} className="text-accent-text hover:underline">
                  {t("review.match", { index: i + 1 })}
                </Link>
              ) : (
                <Link key={id} to="/s/$serverId/studio/$studioId" params={{ serverId: server.id, studioId: id }} className="text-accent-text hover:underline">
                  {t("review.match", { index: i + 1 })}
                </Link>
              ),
            )}
          </div>
        )}
        {review.isError && <div className="type-footnote break-words text-danger">{errorMessage(review.error)}</div>}
      </div>
      {c.status === CandidateStatus.PENDING && (
        <>
          {c.matches.length > 1 && (
            <Select
              value={match}
              label={t("review.matches")}
              options={c.matches.map((id, i) => ({ value: id, label: t("review.match", { index: i + 1 }) }))}
              onChange={setMatch}
            />
          )}
          <Button disabled={review.isPending} onClick={() => review.mutate({ id: c.id, accept: true, matchId: c.matches.length > 0 ? match : undefined })}>
            {t("review.accept")}
          </Button>
          <Button variant="secondary" disabled={review.isPending} onClick={() => review.mutate({ id: c.id, accept: false })}>
            {t("review.reject")}
          </Button>
        </>
      )}
    </div>
  );
}
