import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:4534',
      '/login': 'http://127.0.0.1:4534',
      '/ping': 'http://127.0.0.1:4534',
      '/status': 'http://127.0.0.1:4534',
    },
  },
})
