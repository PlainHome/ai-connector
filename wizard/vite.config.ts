/// <reference types="vitest/config" />
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import { mockApi } from './dev/mock.ts'

// The build lands in the Go module, where go:embed picks it up.
// `vite --mode mock` serves a fake engine for looking at the wizard; it is
// never part of a build.
export default defineConfig(({ command, mode }) => ({
  plugins: [react(), ...(command === 'serve' && mode === 'mock' ? [mockApi()] : [])],
  server: {
    host: '127.0.0.1',
    // The wizard bundles the English UI texts from ../catalog as a fallback.
    fs: { allow: ['..'] },
  },
  build: {
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
  },
  test: {
    environment: 'jsdom',
  },
}))
