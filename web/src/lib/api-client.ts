import axios, { type AxiosError, type AxiosRequestConfig } from 'axios'
import { getToken, removeToken } from '@/utils/token'
import type { ApiResponse } from '@/types'

export class ApiError extends Error {
  status?: number
  code?: number

  constructor(message: string, status?: number, code?: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export const apiClient = axios.create({
  baseURL: '/api/v1',
  timeout: 30_000,
})

apiClient.interceptors.request.use((config) => {
  const token = getToken()
  if (token && !config.headers.Authorization && config.url !== '/auth/login')
    config.headers.Authorization = `Bearer ${token}`
  return config
})

apiClient.interceptors.response.use(
  (response) => response,
  (error: AxiosError<ApiResponse<unknown>>) => {
    if (axios.isCancel(error)) return Promise.reject(error)
    const response = error.response
    const url = error.config?.url || ''
    if (
      response?.status === 401 &&
      !url.includes('/auth/login') &&
      error.config?.headers.Authorization === 'Bearer ' + getToken()
    ) {
      removeToken()
      window.dispatchEvent(new Event('nch-session-changed'))
    }
    const message =
      response?.data?.message ||
      (error.code === 'ECONNABORTED' ? '请求超时，请稍后重试' : '网络请求失败')
    return Promise.reject(new ApiError(message, response?.status, response?.data?.code))
  },
)

export async function request<T>(config: AxiosRequestConfig, signal?: AbortSignal): Promise<T> {
  const response = await apiClient.request<ApiResponse<T>>({ ...config, signal })
  return response.data.data
}

export function isAbortError(error: unknown): boolean {
  return axios.isCancel(error) || (error instanceof DOMException && error.name === 'AbortError')
}
