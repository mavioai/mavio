// The files that associate mavio.dev's link page with Mavio's apps
// (docs/mavio-dev.md §2): Apple's apple-app-site-association for Universal
// Links and Android's assetlinks.json for App Links, so that a phone's
// camera opens a television's code in the app when it is installed.

/** The apps a link of mavio.dev opens. */
export interface AppLinks {
  /** The Apple apps, as <team ID>.<bundle ID>. */
  apple: string[];
  /** The Android app's package and the SHA-256 fingerprints of the certificates it is signed with. */
  android: { packageName: string; fingerprints: string[] };
}

/** The paths an app opens: a television's code, with or without it filled in. */
export const appLinkPaths = ["/link"];

/** appLinksOf returns the apps a link opens, from the Worker's comma-separated bindings. */
export function appLinksOf(apple: string | undefined, androidFingerprints: string | undefined): AppLinks {
  const list = (s: string | undefined) => (s ?? "").split(",").map((v) => v.trim()).filter(Boolean);
  return { apple: list(apple), android: { packageName: "dev.mavio.app", fingerprints: list(androidFingerprints) } };
}

/** serveAppLinks answers a request for one of the association files, or undefined for any other path. */
export function serveAppLinks(pathname: string, links: AppLinks): Response | undefined {
  switch (pathname) {
    case "/.well-known/apple-app-site-association":
      if (links.apple.length === 0) return notFound();
      return Response.json({
        applinks: { details: [{ appIDs: links.apple, components: appLinkPaths.map((p) => ({ "/": p, comment: "A television's code." })) }] },
      });
    case "/.well-known/assetlinks.json":
      if (links.android.fingerprints.length === 0) return notFound();
      return Response.json([
        {
          relation: ["delegate_permission/common.handle_all_urls"],
          target: {
            namespace: "android_app",
            package_name: links.android.packageName,
            sha256_cert_fingerprints: links.android.fingerprints,
          },
        },
      ]);
  }
  return undefined;
}

const notFound = () => new Response("Not Found", { status: 404 });
