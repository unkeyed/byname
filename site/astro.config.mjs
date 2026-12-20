import { defineConfig } from "astro/config";
import node from "@astrojs/node";
import { origin } from "./src/lib/site.ts";

// Astro renders HTML on request, so the middleware can set headers and
// add the analytics tag from the runtime environment. The Node adapter's
// standalone server serves it all; Unkey sends traffic to PORT 8080.
export default defineConfig({
  site: origin,
  output: "server",
  adapter: node({ mode: "standalone" }),
  // Old URLs people and crawlers already try. The canonical page is the destination.
  redirects: {
    "/pricing": { status: 301, destination: "/cost" },
    "/compare": { status: 301, destination: "/alternatives" },
    "/vs": { status: 301, destination: "/alternatives" },
    "/vs/peec-ai": { status: 301, destination: "/alternatives/peec-ai" },
    "/vs/profound": { status: 301, destination: "/alternatives/profound" },
    "/vs/otterly": { status: 301, destination: "/alternatives/otterly" },
    "/vs/semrush": { status: 301, destination: "/alternatives/semrush" },
    "/vs/ahrefs": { status: 301, destination: "/alternatives/ahrefs" },
  },
  devToolbar: { enabled: false },
  // Keep highlighted comments legible on the navy code panels in both themes.
  markdown: { shikiConfig: { theme: "github-dark-default" } },
  // Emit every asset, fonts included, as a file instead of a data: URL, so
  // the Content-Security-Policy can stay at font-src 'self'.
  vite: { build: { assetsInlineLimit: 0 } },
});
