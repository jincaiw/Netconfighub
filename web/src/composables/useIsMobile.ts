import { computed, onMounted, onUnmounted, ref } from 'vue'

// 全局共享一个视口宽度与单个 resize 监听，避免每个组件重复注册。
const width = ref(typeof window !== 'undefined' ? window.innerWidth : 1280)
let listeners = 0

function onResize(): void {
  width.value = window.innerWidth
}

/** 响应式断点判断：默认 768px，与全局断点契约一致。 */
export function useIsMobile(breakpoint = 768) {
  const isMobile = computed(() => width.value < breakpoint)

  onMounted(() => {
    if (listeners === 0) window.addEventListener('resize', onResize)
    listeners += 1
  })

  onUnmounted(() => {
    listeners = Math.max(0, listeners - 1)
    if (listeners === 0) window.removeEventListener('resize', onResize)
  })

  return { isMobile, width }
}
