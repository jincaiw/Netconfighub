import { useCallback, useEffect, useState } from 'react'

// Keep data visible during refresh, but never show responses for another page or device.
export function useDetailData<T>(query: () => Promise<T>, refreshMs = 0) {
  const [revision, setRevision] = useState(0)
  const [state, setState] = useState<{ query: () => Promise<T>; data?: T; error?: string }>()
  useEffect(() => {
    let stopped = false
    let timer: number | undefined
    const load = async () => {
      try {
        const data = await query()
        if (!stopped) setState({ query, data })
      } catch (err) {
        if (!stopped)
          setState({ query, error: err instanceof Error ? err.message : '数据加载失败' })
      } finally {
        if (!stopped && refreshMs) timer = window.setTimeout(load, refreshMs)
      }
    }
    void load()
    return () => {
      stopped = true
      window.clearTimeout(timer)
    }
  }, [query, revision, refreshMs])
  const current = state?.query === query ? state : undefined
  const refresh = useCallback(() => setRevision((n) => n + 1), [])
  return { data: current?.data, error: current?.error, refresh }
}
