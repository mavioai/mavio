// A studio's page (docs/clients.md §6.3.32), opened from the studios and
// networks on an item's details: its logo, names and kind, Follow for the
// server's administrators, and the movies, series and JAV works of the
// server it is credited on.
import { artwork, errorMessage, isNotFound, type ServerEntry, useServer, useStudio, useStudioItems } from "@mavio/client-ts";
import { ImageKind, ItemKind, StudioKind } from "@mavio/proto/mavio/library/v1/item_pb";
import type { Studio } from "@mavio/proto/mavio/library/v1/studio_pb";
import { ListSubject } from "@mavio/proto/mavio/plugin/v1/list_pb";
import { getRouteApi } from "@tanstack/react-router";

import { t } from "../i18n.ts";
import { Grid, ItemCard, Loading, NotFoundView, StatusView } from "../ui.tsx";
import { FollowButton } from "./follow.tsx";

const route = getRouteApi("/s/$serverId/studio/$studioId");

const kindNames: Record<StudioKind, () => string> = {
  [StudioKind.UNSPECIFIED]: () => "",
  [StudioKind.STUDIO]: () => t("studio.studio"),
  [StudioKind.NETWORK]: () => t("studio.network"),
  [StudioKind.MAKER]: () => t("studio.maker"),
  [StudioKind.LABEL]: () => t("studio.label"),
};

export function StudioScreen() {
  const { serverId, studioId } = route.useParams();
  const server = useServer(serverId);
  if (!server?.token) return <StatusView icon="error" title={t("auth.unreachable")} />;
  return <StudioPage key={studioId} server={server} studioId={studioId} />;
}

function StudioPage({ server, studioId }: { server: ServerEntry; studioId: string }) {
  const studio = useStudio(server, studioId);
  const items = useStudioItems(server, studioId);
  if (studio.isPending) return <Loading />;
  if ((studio.isError && isNotFound(studio.error)) || (studio.isSuccess && !studio.data)) return <NotFoundView />;
  if (studio.isError || !studio.data) {
    return <StatusView icon="error" title={t("state.error")} action={{ label: t("action.retry"), onClick: () => void studio.refetch() }} />;
  }
  const all = items.data ?? [];
  const of = (kind: ItemKind) => all.filter((i) => i.kind === kind);
  return (
    <div className="pb-10">
      <Header server={server} studio={studio.data} />
      {[
        [t("person.movies"), of(ItemKind.MOVIE)] as const,
        [t("person.series"), of(ItemKind.SERIES)] as const,
        [t("person.javs"), of(ItemKind.JAV)] as const,
      ].map(
        ([title, list]) =>
          list.length > 0 && (
            <section key={title} className="pt-8">
              <h2 className="px-margin pb-3 type-title3">
                {title} <span className="type-callout text-text-secondary">{list.length}</span>
              </h2>
              <Grid>
                {list.map((i) => (
                  <ItemCard key={i.id} server={server} serverId={server.id} item={i} fluid />
                ))}
              </Grid>
            </section>
          ),
      )}
      {items.isError && <p className="px-margin pt-8 type-body break-words text-danger">{errorMessage(items.error)}</p>}
      {items.isSuccess && all.length === 0 && <p className="px-margin pt-8 type-body text-text-secondary">{t("studio.none")}</p>}
    </div>
  );
}

function Header({ server, studio: s }: { server: ServerEntry; studio: Studio }) {
  const logo = artwork(server, s, ImageKind.LOGO, 480);
  const names = [s.originalName !== s.name ? s.originalName : "", ...s.aliases].filter(Boolean);
  return (
    <header className="flex flex-col gap-6 px-margin pt-8 sm:flex-row sm:items-center">
      {logo && (
        // Logos are drawn on a light plate: most are dark on transparency.
        <div className="flex h-28 w-60 shrink-0 items-center justify-center rounded-[14px] bg-white p-4">
          <img src={logo.url} alt="" className="max-h-full max-w-full object-contain" />
        </div>
      )}
      <div className="flex min-w-0 flex-col items-start gap-2">
        <h1 className="type-title1">{s.name}</h1>
        <p className="type-callout text-text-secondary">{[kindNames[s.kind](), names.length > 0 && t("person.alsoKnownAs", { names: names.join(", ") })].filter(Boolean).join(" · ")}</p>
        <FollowButton server={server} subject={{ kind: ListSubject.STUDIO, id: s.id, name: s.name, externalIds: s.externalIds }} />
      </div>
    </header>
  );
}
