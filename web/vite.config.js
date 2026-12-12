import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// In development the API runs separately (deploy/local/api.sh); the dev server forwards /api to it.
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    proxy: {
      '/api': process.env.API_URL || 'http://localhost:8080',
    },
  },
})
