// mavio.dev's Worker: the API under /api, the pages of TanStack Start with
// the documentation's search at /api/search, and the Durable Objects of the
// push to servers, and the files associating the link page with Mavio's
// apps (docs/mavio-dev.md §2, §3).
import handler from "@tanstack/react-start/server-entry";

import { env } from "cloudflare:workers";

import { appLinksOf, serveAppLinks } from "./server/app-links.ts";
import { serveApi } from "./server/serve.ts";

export { NoticeHub } from "./server/notice-hub.ts";

export default {
  async fetch(req: Request, _env: unknown, ctx: ExecutionContext): Promise<Response> {
    const { pathname } = new URL(req.url);
    if (pathname.startsWith("/api/") && pathname !== "/api/search") return serveApi(req, ctx);
    if (pathname.startsWith("/.well-known/")) {
      const res = serveAppLinks(pathname, appLinksOf(env.APPLE_APP_IDS, env.ANDROID_CERT_FINGERPRINTS));
      if (res) return res;
    }
    return handler.fetch(req);
  },
};
