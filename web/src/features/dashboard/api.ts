import { request } from '@/lib/api-client'
import { browserZone } from '@/utils/datetime'
import type { Device, PaginatedResponse } from '@/types'
export function dashboardDevices(signal?: AbortSignal) {
  return request<PaginatedResponse<Device>>(
    { method: 'GET', url: '/devices', params: { page: 1, page_size: 1 } },
    signal,
  )
}
export function dashboardFailed(signal?: AbortSignal) {
  return request<PaginatedResponse<Device>>(
    { method: 'GET', url: '/failed-devices', params: { page: 1, page_size: 1 } },
    signal,
  )
}
export function dashboardAlerts(signal?: AbortSignal) {
  return request<{ count: number }>({ method: 'GET', url: '/alerts/unread-count' }, signal)
}
export function backupSummary(signal?: AbortSignal) {
  return request<{ date: string; success: number; failed: number }[]>(
    { method: 'GET', url: '/backups/summary', params: { time_zone: browserZone() } },
    signal,
  )
}
