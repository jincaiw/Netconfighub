import { request } from '@/lib/api-client'
export function changePassword(data: { old_password: string; new_password: string }) {
  return request<null>({ method: 'PUT', url: '/auth/change-password', data })
}
