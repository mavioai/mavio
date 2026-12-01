// The libraries of every server, grouped by server in the user's order.
import { libraryImageUrl, useLibraries, useSignedIn } from "@mavio/client-ts";
import { Link } from "@tanstack/react-router";

import { t } from "../i18n.ts";
import { Icon } from "../icon.tsx";
import { Artwork, libraryName, ScreenTitle } from "../ui.tsx";

export function LibrariesScreen() {
  const all = useLibraries();
  const several = useSignedIn().length > 1;
  return (
    <div className="pb-7">
      <ScreenTitle>{t("nav.libraries")}</ScreenTitle>
      {all.map(({ server, libraries, pending, error }) => (
        <section key={server.id} className="py-3">
          {several && <h2 className="px-margin pb-2 type-title3">{server.name}</h2>}
          {error && (
            <p className="flex items-center gap-2 px-margin type-callout text-text-tertiary">
              <Icon name="offline" size={18} />
              {t("home.serverUnreachable", { server: server.name })}
            </p>
          )}
          <div
            className="grid gap-gutter px-margin"
            style={{ gridTemplateColumns: "repeat(auto-fill, minmax(var(--mavio-layout-thumbnail), 1fr))" }}
          >
            {pending &&
              Array.from({ length: 3 }, (_, i) => <div key={i} className="aspect-video rounded-md bg-fill" />)}
            {libraries.map((l) => (
              <Link
                key={l.id}
                to="/s/$serverId/library/$libraryId"
                params={{ serverId: server.id, libraryId: l.id }}
                data-card
                className="group block"
              >
                <Artwork
                  src={libraryImageUrl(server, l, 480)}
                  alt={libraryName(l)}
                  className="aspect-video rounded-md transition"
                />
                <div className="mt-2 type-headline">{libraryName(l)}</div>
              </Link>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}
