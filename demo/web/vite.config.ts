import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import { fileURLToPath, URL } from "node:url";

// Web Demo 直接以 Vite alias 引用 sdks 源码，免去 SDK 预构建步骤。
export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
      "@im/ts-core": fileURLToPath(new URL("../../sdks/ts-core/src/index.ts", import.meta.url)),
      "@im/web": fileURLToPath(new URL("../../sdks/web/src", import.meta.url)),
    },
  },
  server: {
    port: 5174,
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
});
