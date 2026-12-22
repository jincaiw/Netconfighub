import { request } from '@/lib/api-client'
import type { Alert, PaginatedResponse } from '@/types'
export function listAlerts(
  params: Record<string, string | number | undefined>,
  signal?: AbortSignal,
) {
  return request<PaginatedResponse<Alert>>({ method: 'GET', url: '/alerts', params }, signal)
}
export function unreadCount(signal?: AbortSignal) {
  return request<{ count: number }>({ method: 'GET', url: '/alerts/unread-count' }, signal)
}
export function markAlertRead(id: number) {
  return request<null>({ method: 'PUT', url: `/alerts/${id}/read` })
}
export function markAllAlertsRead() {
  return request<null>({ method: 'PUT', url: '/alerts/read-all' })
}
export function deleteAlert(id: number) {
  return request<null>({ method: 'DELETE', url: `/alerts/${id}` })
}
