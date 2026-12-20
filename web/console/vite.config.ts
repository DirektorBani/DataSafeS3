import { fileURLToPath, URL } from "node:url";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

const apiTarget = process.env.DS_API_PROXY || "http://127.0.0.1:9000";

function vendorChunk(id: string): string | undefined {
  if (!id.includes("node_modules")) return undefined;
  if (id.includes("recharts") || id.includes("/d3-") || id.includes("victory-vendor")) return "recharts";
  if (id.includes("@radix-ui")) return "radix";
  if (id.includes("@tanstack")) return "tanstack";
  if (id.includes("i18next")) return "i18next";
  return undefined;
}

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    host: true,
    proxy: {
      "/api": {
        target: apiTarget,
        xfwd: true,
      },
      "/healthz": apiTarget,
      "/metrics": apiTarget,
    },
  },
  preview: {
    port: 4173,
    proxy: {
      "/api": {
        target: apiTarget,
        xfwd: true,
      },
      "/healthz": apiTarget,
      "/metrics": apiTarget,
    },
  },
  build: {
    rollupOptions: {
      output: {
        manualChunks: vendorChunk,
      },
    },
    rolldownOptions: {
      output: {
        manualChunks: vendorChunk,
      },
    },
  },
});
