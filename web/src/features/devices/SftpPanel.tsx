import { useCallback, useState, useEffect } from 'react'
import { RefreshCw } from 'lucide-react'
import { ApiError } from '@/lib/api-client'
import { Modal } from '@/components/ui/Modal'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Pagination } from '@/components/ui/Pagination'
import { useFeedback } from '@/components/ui/Feedback'
import { ErrorState, LoadingState } from '@/components/ui/LoadingState'
import { formatDate } from '@/lib/format'
import type { SftpAccountCredentials } from '@/types'
import * as detailApi from './detail-api'
import { useDetailData } from './useDetailData'
const stageLabels: Record<string, string> = {
  received: '已接收',
  archiving: '归档中',
  archived: '已归档',
  failed: '归档失败',
  rejected: '已拒绝',
}
const formatBytes = (value: number) =>
  value < 1024
    ? `${value} B`
    : value < 1024 * 1024
      ? `${(value / 1024).toFixed(1)} KB`
      : `${(value / 1024 / 1024).toFixed(1)} MB`

export function SftpPanel({ deviceId, onUpdate }: { deviceId: number; onUpdate: () => void }) {
  const [page, setPage] = useState(1)
  const [credentials, setCredentials] = useState<SftpAccountCredentials | null>(null)
  const [confirm, setConfirm] = useState<'reset' | 'revoke' | null>(null)
  const [busy, setBusy] = useState(false)
  const { notify } = useFeedback()
  const query = useCallback(async () => {
    const [status, account, uploads] = await Promise.all([
      detailApi.getSftpStatus(),
      detailApi.getSftpAccount(deviceId).catch((err) => {
        if (err instanceof ApiError && err.status === 404) return null
        throw err
      }),
      detailApi.getSftpUploads(deviceId, { page, page_size: 20 }),
    ])
    return { status, account, uploads }
  }, [deviceId, page])
  const { data, error, refresh } = useDetailData(query, page === 1 ? 5000 : 0)
  const latest = page === 1 ? data?.uploads.items[0] : undefined
  useEffect(() => {
    if (latest) onUpdate()
  }, [latest?.id, latest?.stage, latest?.retry_count, onUpdate])
  async function action(
    fn: () => Promise<SftpAccountCredentials | { message: string }>,
    message: string,
  ) {
    setBusy(true)
    try {
      const result = await fn()
      if (result && 'password' in result) setCredentials(result)
      else notify(message)
      refresh()
    } catch (err) {
      notify(err instanceof Error ? err.message : 'SFTP 操作失败', 'error')
    } finally {
      setBusy(false)
      setConfirm(null)
    }
  }
  const { status, account, uploads } = data || {}
  const active = account?.status === 'active'
  return (
    <>
      {error ? (
        <ErrorState message={error} onRetry={refresh} />
      ) : !data ? (
        <LoadingState />
      ) : (
        <div className="sftp-panel">
          <div className="section-heading">
            <div>
              <h2>SFTP 主动上传</h2>
              <p className="muted">
                {status?.enabled
                  ? '服务已启用 · ' + status.listen_addr
                  : status?.configured
                    ? '服务未监听，请检查端口及主机密钥'
                    : '服务未启用'}
              </p>
            </div>
            <button className="button button-outline" disabled={busy} onClick={refresh}>
              <RefreshCw size={15} />
              刷新记录
            </button>
          </div>
          {status?.fingerprint && (
            <div>
              主机指纹 <code>{status.fingerprint}</code>
            </div>
          )}
          {account ? (
            <>
              <div>
                用户名 <strong>{account.username}</strong> · {active ? '已启用' : '已禁用'} ·
                最近使用 {formatDate(account.last_used_at)}
              </div>
              <div className="row-actions">
                <button
                  className="button button-outline"
                  disabled={busy}
                  onClick={() => setConfirm('reset')}
                >
                  重置口令
                </button>
                <button
                  className="button button-outline"
                  disabled={busy}
                  onClick={() =>
                    void action(
                      () => detailApi.setSftpAccountEnabled(deviceId, !active),
                      active ? '账号已禁用' : '账号已启用',
                    )
                  }
                >
                  {active ? '禁用账号' : '启用账号'}
                </button>
                <button
                  className="button button-danger"
                  disabled={busy}
                  onClick={() => setConfirm('revoke')}
                >
                  撤销账号
                </button>
              </div>
            </>
          ) : (
            <div>
              <button
                className="button button-primary"
                disabled={busy}
                onClick={() =>
                  void action(() => detailApi.createSftpAccount(deviceId), '账号已创建')
                }
              >
                创建上传账号
              </button>
            </div>
          )}
          <h3>最近上传</h3>
          {uploads?.total ? (
            <>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>接收时间</th>
                      <th>大小</th>
                      <th>状态</th>
                      <th>归档时间</th>
                      <th>失败原因</th>
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {uploads.items.map((item) => (
                      <tr key={item.id}>
                        <td>{formatDate(item.received_at)}</td>
                        <td>{formatBytes(item.received_bytes)}</td>
                        <td>
                          {stageLabels[item.stage] || item.stage}
                          {item.retry_at && <div>下次重试 {formatDate(item.retry_at)}</div>}
                        </td>
                        <td>{formatDate(item.archived_at)}</td>
                        <td className="reason-cell">{item.failure_reason || '-'}</td>
                        <td>
                          {item.stage === 'failed' && (
                            <button
                              className="link-button"
                              disabled={busy}
                              onClick={() =>
                                void action(
                                  () => detailApi.retrySftpUpload(item.id),
                                  '已重新排队归档',
                                )
                              }
                            >
                              重试
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <Pagination page={page} pageSize={20} total={uploads.total} onChange={setPage} />
            </>
          ) : (
            <div className="empty compact">暂无上传记录</div>
          )}
        </div>
      )}
      {credentials && (
        <Modal label="上传账号口令" onClose={() => setCredentials(null)}>
          <div className="dialog-head">
            <h2>上传账号口令</h2>
          </div>
          <p>请立即保存，关闭后将无法再次查看。</p>
          <p>用户名 {credentials.account.username}</p>
          <p>
            口令 <code>{credentials.password}</code>
          </p>
          <div className="dialog-actions">
            <button className="button button-primary" onClick={() => setCredentials(null)}>
              已保存
            </button>
          </div>
        </Modal>
      )}
      {confirm && (
        <ConfirmDialog
          title={confirm === 'reset' ? '重置上传口令' : '撤销上传账号'}
          description={
            confirm === 'reset'
              ? '原口令将立即失效，请同步修改设备的上传配置。'
              : '撤销后该设备将无法再使用此账号上传配置。'
          }
          pending={busy}
          onClose={() => setConfirm(null)}
          onConfirm={() =>
            void (confirm === 'reset'
              ? action(() => detailApi.resetSftpAccount(deviceId), '口令已重置')
              : action(() => detailApi.revokeSftpAccount(deviceId), '账号已撤销'))
          }
        />
      )}
    </>
  )
}
