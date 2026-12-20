import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

const hostedPageCSP =
  "default-src 'self'; script-src 'self' blob: 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' blob: 'unsafe-inline'; img-src 'self' blob: data: http://127.0.0.1:* http://localhost:*; font-src 'self' data: blob:; frame-src 'self' blob: http://127.0.0.1:* http://localhost:*; worker-src 'self' blob:; connect-src 'self' blob: data: http://127.0.0.1:* http://localhost:*; object-src 'none'; base-uri 'self'";

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: "neoread-hosted-page-csp",
      transformIndexHtml: {
        order: "pre",
        handler(html, ctx) {
          if (ctx.server || ctx.filename.endsWith("migration.html")) return html;
          return html.replace(
            "<head>",
            `<head>\n    <meta http-equiv="Content-Security-Policy" content="${hostedPageCSP}" />`,
          );
        },
      },
    },
  ],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": { target: "http://127.0.0.1:17840" },
      "/pub": { target: "http://127.0.0.1:17840" },
    },
  },
  build: {
    target: "es2022",
    rollupOptions: { input: { main: "index.html", migration: "migration.html" } },
  },
});
