import { request } from '@/lib/api-client'
import type { ApiToken } from '@/types'

export function listTokens(signal?: AbortSignal) {
  return request<ApiToken[]>({ method: 'GET', url: '/tokens' }, signal)
}
export function createToken(data: { name: string; expires_at: string }) {
  return request<ApiToken>({ method: 'POST', url: '/tokens', data })
}
export function deleteToken(id: number) {
  return request<null>({ method: 'DELETE', url: `/tokens/${id}` })
}
export function listConfigs(signal?: AbortSignal) {
  return request<Array<{ key: string; value: string }>>({ method: 'GET', url: '/configs' }, signal)
}
export function saveConfigs(values: Record<string, string>) {
  return request<null>({ method: 'PUT', url: '/configs', data: { values } })
}
