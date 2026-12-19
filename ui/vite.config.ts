import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";
import { apply, changes } from "./primer-tokens.ts";

// The gh-site server the dev server sends API calls to: the one mise run dev
// starts for this worktree, or else the usual one.
const API = process.env.GH_SITE_API ?? "http://localhost:7744";
const apiPort = new URL(API).port;
// mise run dev gives both servers the same token. The dev server puts it into
// each API call as the session cookie, which the browser holds only for the
// gh-site server's own port.
const token = process.env.GH_SITE_TOKEN ?? "";

// primerTokens gives sizes Primer writes as they are from gh-site's tokens,
// as Primer's CSS is loaded (primer-tokens.ts says which and why).
const primerTokens = {
  name: "primer-tokens",
  enforce: "pre" as const,
  transform(code: string, id: string) {
    // the file as text, as a test reads it, is Primer's own
    if (/[?&](raw|url)\b/.test(id)) return undefined;
    const file = Object.keys(changes).find((f) => id.split("?")[0].endsWith(f));
    return file ? { code: apply(code, changes[file]), map: null } : undefined;
  },
};

export default defineConfig({
  plugins: [react(), primerTokens],
  // The build goes where the Go binary embeds it from.
  build: { outDir: "../internal/webui/dist", emptyOutDir: true },
  server: {
    // The page and the API it calls are on this server, so no other origin
    // needs it. Vite's default lets any localhost page read it.
    cors: false,
    // GitHub's images come through the server's /proxy, as the API does
    proxy: Object.fromEntries(
      ["/api", "/proxy"].map((path) => [
        path,
        {
          target: API,
          changeOrigin: true,
          configure: (proxy) => {
            proxy.on("proxyReq", (req) => {
              if (token) req.setHeader("Cookie", `gh_site_${apiPort}=${token}`);
            });
            // Before the server has started, or while it starts again after a
            // Go change, the page is told so, not given a bare 500.
            proxy.on("error", (_err, _req, res) => {
              if (!("writeHead" in res) || res.headersSent) return;
              res.writeHead(503, { "Content-Type": "application/json" });
              res.end(JSON.stringify({ error: `gh-site is not answering at ${API}` }));
            });
          },
        },
      ]),
    ),
  },
  test: { environment: "happy-dom", globals: true, setupFiles: ["src/test/setup.ts"] },
});
