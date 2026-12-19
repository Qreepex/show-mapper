import adapter from "@sveltejs/adapter-static";
import { sveltekit } from "@sveltejs/kit/vite";
import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vite";

// SvelteKit 3 took the config out of svelte.config.js: it now lives here.
// ($lib was replaced by subpath imports - see "imports" in package.json.)
export default defineConfig({
  plugins: [
    sveltekit({
      preprocess: vitePreprocess(),
      // SPA, built straight into the Go package dir so `go build` embeds it
      // (internal/server/embed.go). Run `make web` (or npm run build) before go build.
      adapter: adapter({
        pages: "../internal/server/dist",
        assets: "../internal/server/dist",
        fallback: "200.html",
      }),
    }),
  ],
  server: {
    port: 5173,
    open: true, // spawn the default browser in dev too
    proxy: {
      // dev: go backend runs via `go run ./cmd/show-mapper` (or a release binary)
      "/api": "http://localhost:8484",
      "/ws": { target: "ws://localhost:8484", ws: true },
    },
  },
});
