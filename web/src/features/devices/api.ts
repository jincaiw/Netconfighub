import { apiClient, request } from '@/lib/api-client'
import type { Device, DeviceCreateRequest, Group, ImportResult, PaginatedResponse } from '@/types'

export function listDevices(
  params: Record<string, string | number | undefined>,
  signal?: AbortSignal,
) {
  return request<PaginatedResponse<Device>>({ method: 'GET', url: '/devices', params }, signal)
}
export function createDevice(data: DeviceCreateRequest) {
  return request<Device>({ method: 'POST', url: '/devices', data })
}
export function updateDevice(id: number, data: Partial<DeviceCreateRequest>) {
  return request<Device>({ method: 'PUT', url: `/devices/${id}`, data })
}
export function deleteDevice(id: number) {
  return request<null>({ method: 'DELETE', url: `/devices/${id}` })
}
export function setDeviceEnabled(id: number, enabled: boolean) {
  return request<Device>({ method: 'PUT', url: `/devices/${id}/${enabled ? 'enable' : 'disable'}` })
}
export function triggerBackup(id: number) {
  return request<null>({ method: 'POST', url: `/devices/${id}/backup` })
}
export async function importDevices(file: File) {
  const data = new FormData()
  data.append('file', file)
  return request<ImportResult>({
    method: 'POST',
    url: '/devices/import',
    data,
    headers: { 'Content-Type': 'multipart/form-data' },
  })
}
export async function exportDevices() {
  const response = await apiClient.get<Blob>('/devices/export', { responseType: 'blob' })
  return response.data
}
async function allPages<T>(url: string, signal?: AbortSignal) {
  const items: T[] = []
  for (let page = 1; ; page++) {
    const result = await request<PaginatedResponse<T>>(
      { method: 'GET', url, params: { page, page_size: 100 } },
      signal,
    )
    items.push(...result.items)
    if (!result.items.length || items.length >= result.total) return { ...result, items }
  }
}
export const listGroups = (signal?: AbortSignal) => allPages<Group>('/groups', signal)
export const listTargets = (signal?: AbortSignal) => allPages<Device>('/devices', signal)
export function saveGroup(name: string, description: string, id?: number) {
  return request<Group>({
    method: id ? 'PUT' : 'POST',
    url: id ? '/groups/' + id : '/groups',
    data: { name, description },
  })
}
export const deleteGroup = (id: number) => request<null>({ method: 'DELETE', url: '/groups/' + id })
export const backupGroup = (id: number) =>
  request<null>({ method: 'POST', url: '/groups/' + id + '/backup' })
