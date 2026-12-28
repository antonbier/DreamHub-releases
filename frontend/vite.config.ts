import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// The build output goes straight into the Go backend's embed directory —
// see backend/internal/webui. `npm run dev` proxies /api to a locally
// running backend (`go run ./cmd/dreamhub`, default port 8765) so the UI
// can be developed without rebuilding the Go binary on every change.
// The tests name evenings in a fixed local time (a clock set to 20:43 UTC is
// "after the evening slot" in Berlin, not in UTC): run them in that zone wherever
// they run, a CI runner is on UTC.
if (process.env.VITEST) process.env.TZ = 'Europe/Berlin'

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: process.env.DREAMHUB_API ?? 'http://127.0.0.1:8765',
        changeOrigin: false,
      },
    },
  },
  // A mounted page with its axe check can take several seconds when every core of
  // a CI runner is busy; the 5 s default made the library view flaky there.
  test: { environment: 'happy-dom', include: ['src/**/*.test.ts'], testTimeout: 20000, hookTimeout: 20000 },
  build: {
    outDir: '../backend/internal/webui/dist',
    emptyOutDir: true,
  },
})
