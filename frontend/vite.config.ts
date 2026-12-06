import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 前后端分离：dev 经 proxy 同源访问 dashboardd 网关（缺省 :8086，经 AIPM_GATEWAY 覆盖），
// 生产构建产物 dist/ 可独立部署（nginx/对象存储），届时经 -cors-origins 放行。
const gateway = process.env.AIPM_GATEWAY || 'http://127.0.0.1:8086'

export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    // 显式绑定 IPv4：Node 22 下 vite 缺省只监听 [::1]，127.0.0.1 不可达
    host: '127.0.0.1',
    proxy: {
      '/api': gateway,
      '/auth': gateway,
      '/connect': gateway,
      '/render': gateway,
      '/action': gateway,
      '/signal': gateway,
    },
  },
})
