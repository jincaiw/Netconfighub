import { request } from '@/lib/api-client'
import type { Baseline, PaginatedResponse } from '@/types'
export function listBaselines(
  params: Record<string, string | number | undefined>,
  signal?: AbortSignal,
) {
  return request<PaginatedResponse<Baseline>>({ method: 'GET', url: '/baselines', params }, signal)
}
export function createBaseline(
  data: Pick<Baseline, 'scope' | 'content'> & Partial<Pick<Baseline, 'device_id' | 'group_id'>>,
) {
  return request<Baseline>({ method: 'POST', url: '/baselines', data })
}
export function updateBaseline(
  id: number,
  data: Partial<Pick<Baseline, 'scope' | 'content' | 'device_id' | 'group_id'>>,
) {
  return request<Baseline>({ method: 'PUT', url: `/baselines/${id}`, data })
}
export function deleteBaseline(id: number) {
  return request<null>({ method: 'DELETE', url: `/baselines/${id}` })
}
