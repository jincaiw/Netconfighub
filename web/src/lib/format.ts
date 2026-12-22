export { formatDateTime as formatDate } from '@/utils/datetime'
export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  anchor.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export const backupStatus: Record<string, string> = {
  never: '未备份',
  success: '成功',
  pending: '排队中',
  running: '备份中',
  failed: '失败',
  retrying: '等待重试',
  timeout: '超时',
  skipped: '已跳过',
  cancelled: '已取消',
}

// Older failures recommended disabling verification. Preserve the stored event
// and show the same corrective action as the current SSH collector.
export function formatBackupMessage(message?: string | null) {
  if (!message) return ''
  return message.replace(
    '未配置 NCH_SSH_KNOWN_HOSTS；如确需跳过校验请显式设置 NCH_SSH_ALLOW_INSECURE=true',
    '请将 NCH_SSH_KNOWN_HOSTS 指向已核验的 known_hosts 文件',
  )
}
