import { request } from '@/lib/api-client'
import type { AuditLog, PaginatedResponse } from '@/types'
export function listAuditLogs(
  params: Record<string, string | number | undefined>,
  signal?: AbortSignal,
) {
  return request<PaginatedResponse<AuditLog>>({ method: 'GET', url: '/audit-logs', params }, signal)
}
