import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 3000,
    proxy: {
      '/api': 'http://localhost:8080',
      '/ws': {
        target: 'ws://localhost:8080',
        ws: true
      },
      '/join.sh': 'http://localhost:8080'
    }
  },
  build: {
    // Split stable vendor code out of the route chunks: an app update
    // re-downloads only the changed route bundle while react/tanstack/xterm
    // stay cached by the browser. Rolldown (Vite 8) needs the function form.
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('node_modules')) return undefined
          if (/node_modules[\\/](react|react-dom|scheduler)[\\/]/.test(id)) return 'react'
          if (/node_modules[\\/]@tanstack[\\/]/.test(id)) return 'tanstack'
          if (/node_modules[\\/](@xterm[\\/])?xterm/.test(id)) return 'xterm'
          return undefined
        }
      }
    }
  }
})
