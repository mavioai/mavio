// mavio.dev's Worker (docs/mavio-dev.md §6). The secrets are set with
// `cf workers secrets update`; .env.local holds development's.
import { bindings, defineConfig, exports } from "cf/config";

import * as entrypoint from "./src/server.ts" with { type: "cf-worker" };

const name = "mavio-website";

// The relays' base URLs by region, each the --url of its relay; without
// them there are no relays.
const relays: Record<string, string> = { hil: "https://relay-hil.mavio.dev" };

export default defineConfig(({ mode }) => ({
  worker: {
    name,
    entrypoint,
    compatibilityDate: "2026-09-01",
    compatibilityFlags: ["nodejs_compat"],
    domains: ["mavio.dev"],
    env: {
      // In development, DEV_ORIGIN serves it at another address, such as
      // the HTTPS one other devices on the network reach (vite.config.ts).
      BASE_URL: bindings.text(mode === "development" ? (process.env.DEV_ORIGIN ?? "http://localhost:18174") : "https://mavio.dev"),
      APP_URL: bindings.text("https://app.mavio.dev"),
      ACME_DOMAIN: bindings.text("acme.mavio.dev"),
      HYPERDRIVE: bindings.hyperdrive({
        // "mavio": pg-cluster's mavio database, reached at
        // db.mavio.dev through a Cloudflare Tunnel behind Access.
        id: "8861c3aaafbf4907a3f1dd25b27cf07c",
        // In development, the Compose PostgreSQL's mavio_dev, at
        // DEV_DATABASE_URL in its own container (compose.mavio-dev.yaml).
        dev: { connectionString: process.env.DEV_DATABASE_URL ?? "postgres://mavio_dev:mavio_dev@localhost:15432/mavio_dev" },
      }),
      NOTICES: bindings.durableObject({ worker: name, exportName: "NoticeHub" }),
      // The e-mails verifying addresses and resetting passwords.
      EMAIL: bindings.sendEmail({ allowedSenderAddresses: ["noreply@mavio.dev"] }),
      // Per client address and minute: passwords, codes and PINs tried,
      // e-mails sent, and link codes and devices' sessions asked for.
      CREDENTIALS_LIMIT: bindings.rateLimit({ namespace: "1001", simple: { limit: 10, period: 60 } }),
      MAIL_LIMIT: bindings.rateLimit({ namespace: "1002", simple: { limit: 3, period: 60 } }),
      CODES_LIMIT: bindings.rateLimit({ namespace: "1003", simple: { limit: 30, period: 60 } }),
      BETTER_AUTH_SECRET: bindings.secret(),
      CLOUDFLARE_ZONE_ID: bindings.secret(),
      CLOUDFLARE_API_TOKEN: bindings.secret(),
      GOOGLE_CA_PROJECT: bindings.secret(),
      GOOGLE_CA_CREDENTIALS: bindings.secret(),
      RELAYS: Object.keys(relays).length > 0 && bindings.json(relays),
      RELAY_TICKET_SECRET: bindings.secret(),
      // Mavio Pass on Stripe Billing: the recurring prices of $4 a month
      // and $35 a year, the API key and the webhook's signing secret. These
      // prices are the Mavio sandbox's, until Stripe is set up live.
      STRIPE_PRICE_MONTH: bindings.text("price_1Ub04x0BQ5QnX1aYvmHvtp7q"),
      STRIPE_PRICE_YEAR: bindings.text("price_1Ub04z0BQ5QnX1aYJ58rZQdF"),
      STRIPE_SECRET_KEY: bindings.secret(),
      // The apps a link to a television's code opens (app-links.ts): the
      // Apple apps as <team ID>.<bundle ID>, and the SHA-256 fingerprints
      // of the certificates the Android app is signed with, set where the
      // site is deployed (a development build's are its own machine's).
      APPLE_APP_IDS: bindings.text(process.env.APPLE_APP_IDS ?? "C4HNKZJ78X.dev.mavio.app"),
      ANDROID_CERT_FINGERPRINTS: bindings.text(process.env.ANDROID_CERT_FINGERPRINTS ?? ""),
      STRIPE_WEBHOOK_SECRET: bindings.secret(),
    },
    exports: { NoticeHub: exports.durableObject({ storage: "sqlite" }) },
    observability: { enabled: true },
  },
}));
