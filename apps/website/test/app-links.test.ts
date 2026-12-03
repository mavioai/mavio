import { describe, expect, test } from "vitest";

import { appLinksOf, serveAppLinks } from "../src/server/app-links.ts";

describe("app links", () => {
  const links = appLinksOf("TEAM.dev.mavio.app, ", "AA:BB,CC:DD");

  test("associate the link page with the Apple apps", async () => {
    const res = serveAppLinks("/.well-known/apple-app-site-association", links);
    expect(res?.headers.get("content-type")).toContain("application/json");
    expect(await res?.json()).toEqual({
      applinks: { details: [{ appIDs: ["TEAM.dev.mavio.app"], components: [{ "/": "/link", comment: "A television's code." }] }] },
    });
  });

  test("associate the site with the Android app's certificates", async () => {
    const res = serveAppLinks("/.well-known/assetlinks.json", links);
    expect(await res?.json()).toEqual([
      {
        relation: ["delegate_permission/common.handle_all_urls"],
        target: { namespace: "android_app", package_name: "dev.mavio.app", sha256_cert_fingerprints: ["AA:BB", "CC:DD"] },
      },
    ]);
  });

  test("are not found when no app is configured, and leave other paths alone", () => {
    const none = appLinksOf(undefined, "");
    expect(serveAppLinks("/.well-known/apple-app-site-association", none)?.status).toBe(404);
    expect(serveAppLinks("/.well-known/assetlinks.json", none)?.status).toBe(404);
    expect(serveAppLinks("/link", links)).toBeUndefined();
  });
});
