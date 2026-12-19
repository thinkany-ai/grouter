import path from 'path'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    // The Go server embeds ../dist. Keep one canonical frontend artifact so
    // the 8080 UI can never drift from the Vite source build.
    outDir: '../dist',
    emptyOutDir: true,
  },
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  server: {
    port: 18012,
    strictPort: true,
    proxy: {
      '/api': 'http://localhost:18013',
    },
  },
})
