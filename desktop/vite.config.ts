import { resolve } from "node:path"
import vue from "@vitejs/plugin-vue"
import { defineConfig } from "vitest/config"
import electron from "vite-plugin-electron/simple"

export default defineConfig({
  root: resolve(__dirname, "../front"),
  publicDir: false,
  server: {
    port: 0,
    strictPort: false,
    fs: {
      allow: [
        resolve(__dirname, "../front"),
        resolve(__dirname, "."),
        resolve(__dirname, ".."),
      ],
    },
  },
  resolve: {
    dedupe: ["vue", "@vue/runtime-core", "@vue/runtime-dom"],
    alias: [
      {
        find: /^@element-plus\/icons-vue(?:\?.*)?$/,
        replacement: resolve(
          __dirname,
          "../front/src/components/icons/element-plus-icons.ts",
        ),
      },
      {
        find: "@",
        replacement: resolve(__dirname, "../front/src"),
      },
    ],
  },
  optimizeDeps: {
    exclude: ["@element-plus/icons-vue"],
  },
  build: {
    emptyOutDir: true,
    outDir: resolve(__dirname, "dist/renderer"),
    rollupOptions: {
      input: {
        main: resolve(__dirname, "../front/index.html"),
      },
      output: {
        entryFileNames: "assets/[name]-[hash].js",
        chunkFileNames: "assets/[name]-[hash].js",
        assetFileNames: "assets/[name]-[hash][extname]",
      },
    },
  },
  test: {
    root: __dirname,
    environment: "jsdom",
    include: ["src/**/*.test.ts", "src/**/*.spec.ts"],
    passWithNoTests: true,
  },
  plugins: [
    vue(),
    electron({
      main: {
        entry: resolve(__dirname, "src/main/index.ts"),
        vite: {
          build: {
            outDir: resolve(__dirname, "dist/main"),
            lib: {
              entry: resolve(__dirname, "src/main/index.ts"),
              formats: ["cjs"],
              fileName: () => "[name].cjs",
            },
            rolldownOptions: {
              external: ["electron", "electron-updater", "electron-log", "electron-is-dev"],
              output: {
                format: "cjs",
                entryFileNames: "[name].cjs",
              },
            },
          },
        },
      },
      preload: {
        input: {
          index: resolve(__dirname, "src/preload/index.ts"),
        },
        vite: {
          build: {
            outDir: resolve(__dirname, "dist/preload"),
            rollupOptions: {
              external: ["electron"],
              output: {
                entryFileNames: "[name].cjs",
                chunkFileNames: "[name].cjs",
                codeSplitting: true,
              },
            },
          },
        },
      },
    }),
  ],
})
