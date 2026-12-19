import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// The gh-site server the dev server sends API calls to: the one mise run dev
// starts for this worktree, or else the usual one.
const API = process.env.GH_SITE_API ?? "http://localhost:7744";
const apiPort = new URL(API).port;
// mise run dev gives both servers the same token. The dev server puts it into
// each API call as the session cookie, which the browser holds only for the
// gh-site server's own port.
const token = process.env.GH_SITE_TOKEN ?? "";

// The build goes where the Go binary embeds it from.
export default defineConfig({
  plugins: [react()],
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
