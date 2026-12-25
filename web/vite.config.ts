import { defineConfig } from 'vite'

const target = process.env.TRACKER_API || 'http://127.0.0.1:8080'
export default defineConfig({
  server: {
    proxy: {
      '/health': target,
      '/metrics': target,
      '/v1': { target, ws: true },
    },
  },
  build: { outDir: 'static/dist', emptyOutDir: true },
})
