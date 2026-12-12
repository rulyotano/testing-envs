import { onMounted, onBeforeUnmount } from 'vue'

// Runs fn now and every `ms` while the component is mounted. Skips a tick while the
// previous call is still running.
export function usePolling(fn, ms = 10000) {
  let timer = null
  let running = false
  const tick = async () => {
    if (running) return
    running = true
    try {
      await fn()
    } finally {
      running = false
    }
  }
  onMounted(() => {
    tick()
    timer = setInterval(tick, ms)
  })
  onBeforeUnmount(() => clearInterval(timer))
  return tick
}
