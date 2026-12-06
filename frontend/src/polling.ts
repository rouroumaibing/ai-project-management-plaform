import { onUnmounted } from 'vue'

// 列表页轮询：只在调用方显式 start() 后运行，组件卸载即清理，避免详情页/看板被无谓刷新。
export function usePolling(load: () => Promise<void>, intervalMs = 15000) {
  let timer: number | undefined
  const start = () => {
    if (timer === undefined) {
      timer = window.setInterval(() => {
        void load().catch(() => { /* 轮询失败保留上次结果，不打断页面 */ })
      }, intervalMs)
    }
  }
  const stop = () => {
    if (timer !== undefined) {
      window.clearInterval(timer)
      timer = undefined
    }
  }
  onUnmounted(stop)
  return { start, stop }
}
