import { request } from '@/lib/api-client'
import type { Device, PaginatedResponse } from '@/types'
export function listFailedDevices(
  params: Record<string, string | number | undefined>,
  signal?: AbortSignal,
) {
  return request<PaginatedResponse<Device>>(
    { method: 'GET', url: '/failed-devices', params },
    signal,
  )
}
