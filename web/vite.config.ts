import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// `npm run dev` serves the UI on :5173 and forwards API calls to the Go
// server from `make dev` on :8080.
const api = "http://localhost:8080";

/**
 * theme.js holds back the first paint, so it ships like the other assets:
 * under a hashed name a browser caches for good, not a request on every visit.
 * It gets the names of the reporting app's files, to start them early.
 */
function themeScript(): Plugin {
  return {
    name: "theme-script",
    apply: "build",
    enforce: "post",
    async generateBundle(_, bundle) {
      const html = bundle["index.html"];
      if (html?.type !== "asset" || !String(html.source).includes('"/theme.js"')) this.error("index.html does not load /theme.js");
      const chunks = Object.values(bundle).filter((f) => f.type === "chunk");
      const pages = chunks.find((c) => c.name === "EntityPages");
      if (!pages) this.error("there is no EntityPages chunk to preload");
      // The page loads the entry itself.
      const files = [pages.fileName, ...pages.imports.filter((f) => !chunks.some((c) => c.isEntry && c.fileName === f))];
      const ref = this.emitFile({ type: "asset", name: "theme.js", source: await this.fs.readFile("public/theme.js") });
      html.source = String(html.source).replace('"/theme.js"', `"/${this.getFileName(ref)}" data-pages="${files.map((f) => "/" + f).join(" ")}"`);
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), themeScript()],
  server: {
    proxy: {
      "^/(?:e/[^/]+/)?v1(?:/|[?]|$)": api,
      "/auth": api,
      "^/(?:e/[^/]+/)?mcp(?:/|[?]|$)": api,
      "/healthz": api,
      "/readyz": api,
    },
  },
});
