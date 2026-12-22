const pad = (n: number) => String(n).padStart(2, '0')
export function localDateKey(date: Date) {
  if (!Number.isFinite(date.getTime())) return ''
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
}
export function localMinute(date: Date) {
  return `${localDateKey(date)}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}
export function earliestExpiry(now = Date.now()) {
  const next = (Math.floor(now / 60000) + 1) * 60000
  const start = new Date(next)
  const offset = start.getTimezoneOffset()
  // On a clock rollback a lower wall-clock minute may still be in the future.
  // Let the picker accept it and use expiryInstant to validate the actual time.
  let end = next + 24 * 3600000
  if (new Date(end).getTimezoneOffset() > offset) {
    let low = next
    while (end - low > 60000) {
      const mid = low + Math.floor((end - low) / 120000) * 60000
      if (new Date(mid).getTimezoneOffset() > offset) end = mid
      else low = mid
    }
    const after = localMinute(new Date(end))
    if (after < localMinute(start)) return after
  }
  return localMinute(start)
}

// datetime-local has no offset. Check the round trip to reject a nonexistent
// local minute in the spring DST gap rather than silently shifting the hour.
export function expiryInstant(local: string, now = Date.now()) {
  const date = new Date(local)
  if (!Number.isFinite(date.getTime()) || localMinute(date) !== local)
    throw new Error('请选择有效的本地日期和时间')
  if (date.getTime() <= now) {
    // Date chooses the first occurrence of a repeated minute. Only use a
    // second occurrence if it maps back to the exact requested local minute.
    const offsetChange =
      new Date(date.getTime() + 24 * 3600000).getTimezoneOffset() - date.getTimezoneOffset()
    const later = new Date(date.getTime() + offsetChange * 60000)
    if (later.getTime() > now && localMinute(later) === local) return later.toISOString()
    throw new Error('过期时间必须晚于当前时间')
  }
  return date.toISOString()
}
export function formatDateTime(value?: string | null) {
  if (!value || value.startsWith('0001-01-01')) return '-'
  const date = new Date(value)
  if (!Number.isFinite(date.getTime())) return '-'
  return localMinute(date).replace('T', ' ') + ':' + pad(date.getSeconds())
}
export function browserZone() {
  return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
}
