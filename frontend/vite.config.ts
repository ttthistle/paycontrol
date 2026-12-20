import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv } from 'vite'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'PAYCONTROL_')
  const target = env.PAYCONTROL_API_URL || 'http://127.0.0.1:8080'

  // Один адрес в браузере нужен для cookie и проверки источника запроса в Go.
  const proxy = { '/api': { target, changeOrigin: false } }

  return {
    plugins: [react()],
    server: { host: '127.0.0.1', port: 5173, strictPort: true, proxy },
    preview: { host: '127.0.0.1', proxy },
  }
})
