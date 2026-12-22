import { useEffect, useRef, useState } from 'react'
import type { Device } from '@/types'

// A successful POST only queues work. Keep the current rows and keyboard focus
// while waiting for an actual change to the recorded attempt.
export function useBackupRefresh(rows: Device[], refresh: () => Promise<void>) {
  const [waiting, setWaiting] = useState<Map<number, { stamp?: string; until: number }>>(
    () => new Map(),
  )
  const load = useRef(refresh)
  useEffect(() => {
    load.current = refresh
  }, [refresh])
  useEffect(() => {
    setWaiting((current) => {
      if (!current.size) return current
      const next = new Map(current)
      for (const [id, entry] of current) {
        const item = rows.find((d) => d.id === id)
        if (
          !item ||
          !item.enabled ||
          item.last_backup_at !== entry.stamp ||
          Date.now() >= entry.until
        )
          next.delete(id)
      }
      return next.size === current.size ? current : next
    })
  }, [rows])
  const frequency =
    waiting.size || rows.some((d) => d.last_backup_status === 'retrying') ? 2000 : 30000
  useEffect(() => {
    let stopped = false
    let timer: number
    let running = false
    async function update() {
      if (document.hidden || running) return
      clearTimeout(timer)
      running = true
      try {
        await load.current()
      } finally {
        running = false
        if (!stopped) timer = window.setTimeout(update, frequency)
      }
    }
    timer = window.setTimeout(update, frequency)
    document.addEventListener('visibilitychange', update)
    return () => {
      stopped = true
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [frequency])
  function track(item: Device) {
    setWaiting((old) =>
      new Map(old).set(item.id, { stamp: item.last_backup_at, until: Date.now() + 120000 }),
    )
  }
  return { waiting, track }
}
