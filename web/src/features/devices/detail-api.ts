import { downloadBlob } from '@/lib/format'
import { apiClient, request } from '@/lib/api-client'
import type {
  BackupTask,
  ConfigVersion,
  Deviation,
  Device,
  DiffResult,
  PaginatedResponse,
  SftpAccount,
  SftpAccountCredentials,
  SftpStatus,
  SftpUpload,
} from '@/types'

export function getDevice(id: number) {
  return request<Device>({ method: 'GET', url: `/devices/${id}` })
}
export function getDeviceConfig(id: number) {
  return request<{ content: string }>({ method: 'GET', url: `/devices/${id}/config` })
}
export function getDeviceVersions(id: number) {
  return request<ConfigVersion[]>({
    method: 'GET',
    url: `/devices/${id}/versions`,
    params: { limit: 100 },
  })
}
export function getDeviceDeviations(
  id: number,
  params: Record<string, string | number | undefined>,
) {
  return request<PaginatedResponse<Deviation>>({
    method: 'GET',
    url: `/devices/${id}/deviations`,
    params,
  })
}
export function getConfigDiff(id: number, from: string, to: string) {
  return request<DiffResult | null>({
    method: 'GET',
    url: `/devices/${id}/diff`,
    params: { from, to },
  })
}
export function getSftpStatus() {
  return request<SftpStatus>({ method: 'GET', url: '/sftp/status' })
}
export function getSftpAccount(id: number) {
  return request<SftpAccount>({ method: 'GET', url: `/devices/${id}/sftp-account` })
}
export function createSftpAccount(id: number) {
  return request<SftpAccountCredentials>({ method: 'POST', url: `/devices/${id}/sftp-account` })
}
export function resetSftpAccount(id: number) {
  return request<SftpAccountCredentials>({
    method: 'POST',
    url: `/devices/${id}/sftp-account/reset`,
  })
}
export function setSftpAccountEnabled(id: number, enabled: boolean) {
  return request<{ message: string }>({
    method: 'PUT',
    url: `/devices/${id}/sftp-account/${enabled ? 'enable' : 'disable'}`,
  })
}
export function revokeSftpAccount(id: number) {
  return request<{ message: string }>({ method: 'DELETE', url: `/devices/${id}/sftp-account` })
}
export function getSftpUploads(id: number, params: Record<string, string | number | undefined>) {
  return request<PaginatedResponse<SftpUpload>>({
    method: 'GET',
    url: `/devices/${id}/sftp-uploads`,
    params,
  })
}
export function retrySftpUpload(id: number) {
  return request<{ message: string }>({ method: 'POST', url: `/sftp-uploads/${id}/retry` })
}

export function getTasks(id: number, page: number) {
  return request<PaginatedResponse<BackupTask>>({
    method: 'GET',
    url: '/backups',
    params: { device_id: id, page, page_size: 20 },
  })
}
export function getTaskConfig(taskId: number) {
  return request<{ content: string }>({ method: 'GET', url: '/backups/' + taskId + '/config' })
}
export async function downloadDiff(id: number, from: string, to: string) {
  const { data } = await apiClient.get<Blob>('/devices/' + id + '/diff-download', {
    params: { from, to },
    responseType: 'blob',
  })
  downloadBlob(data, 'config-diff-' + id + '.txt')
}
export async function exportDeviations(id: number) {
  const { data } = await apiClient.get<Blob>('/deviations/export', {
    params: { device_id: id },
    responseType: 'blob',
  })
  downloadBlob(data, 'deviations-' + id + '.csv')
}
