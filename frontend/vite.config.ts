/// <reference types="vitest/config" />
import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, '.', '')
  return {
    plugins: [react(), tailwindcss()],
    resolve: {
      // "@/..." imports, used by shadcn/ui. URL instead of node:path, so no @types/node is needed.
      alias: { '@': decodeURIComponent(new URL('./src', import.meta.url).pathname) },
    },
    server: {
      port: 5173,
      proxy: {
        '/api': { target: env.DEVTRACK_API_URL || 'http://localhost:8080', changeOrigin: true },
      },
    },
    test: {
      environment: 'jsdom',
      // Node 25 ships a native localStorage that shadows jsdom's; turn it off.
      execArgv: ['--no-experimental-webstorage'],
      setupFiles: ['./src/test/setup.ts'],
      include: ['src/**/*.test.{ts,tsx}'],
    },
  }
})
