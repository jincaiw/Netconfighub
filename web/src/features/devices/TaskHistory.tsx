import { useCallback, useEffect, useState } from 'react'
import { RefreshCw, X } from 'lucide-react'
import { Modal } from '@/components/ui/Modal'
import { Pagination } from '@/components/ui/Pagination'
import { ErrorState, LoadingState } from '@/components/ui/LoadingState'
import { useFeedback } from '@/components/ui/Feedback'
import { backupStatus, formatBackupMessage, formatDate } from '@/lib/format'
import { getTaskConfig, getTasks } from './detail-api'
import { useDetailData } from './useDetailData'

export function TaskHistory({ deviceId, onUpdate }: { deviceId: number; onUpdate: () => void }) {
  const [page, setPage] = useState(1)
  const [preview, setPreview] = useState<{ content: string; id: number } | null>(null)
  const [pending, setPending] = useState(false)
  const { notify } = useFeedback()
  const query = useCallback(() => getTasks(deviceId, page), [deviceId, page])
  const { data, error, refresh } = useDetailData(query, page === 1 ? 3000 : 0)
  const latest = page === 1 ? data?.items[0] : undefined
  useEffect(() => {
    if (latest) onUpdate()
  }, [latest?.id, latest?.status, latest?.retry_count, onUpdate])
  async function open(id: number) {
    setPending(true)
    try {
      setPreview({ id, ...(await getTaskConfig(id)) })
    } catch (err) {
      notify(err instanceof Error ? err.message : '读取配置失败', 'error')
    } finally {
      setPending(false)
    }
  }
  if (error) return <ErrorState message={error} onRetry={refresh} />
  if (!data) return <LoadingState label="正在加载备份记录" />
  return (
    <>
      <div className="section-heading">
        <span className="muted">共 {data.total} 条记录</span>
        <button className="button button-outline" onClick={refresh}>
          <RefreshCw size={15} />
          刷新记录
        </button>
      </div>
      <div className="task-list">
        {data.items.map((task) => (
          <article className="task-item" key={task.id}>
            <div className="section-heading">
              <strong>
                #{task.id} · {task.source === 'sftp_push' ? 'SFTP 上传' : '平台拉取'}
              </strong>
              <span
                className={
                  'badge ' +
                  (task.status === 'success'
                    ? 'success'
                    : ['failed', 'timeout'].includes(task.status)
                      ? 'danger-badge'
                      : '')
                }
              >
                {backupStatus[task.status] || task.status}
              </span>
              {task.status === 'success' && (
                <button
                  className="link-button"
                  disabled={pending}
                  onClick={() => void open(task.id)}
                >
                  查看配置
                </button>
              )}
            </div>
            <dl>
              {[
                ['创建', task.created_at],
                ['开始', task.started_at],
                ['结束', task.finished_at],
                ['下次重试', task.retry_at],
              ].map(([label, value]) =>
                value ? (
                  <div key={label}>
                    <dt>{label}</dt>
                    <dd>{formatDate(value)}</dd>
                  </div>
                ) : null,
              )}
            </dl>
            {task.retry_count > 0 && <small>失败尝试 {task.retry_count} 次</small>}
            {task.failure_reason && (
              <div className="text-danger">{formatBackupMessage(task.failure_reason)}</div>
            )}
          </article>
        ))}
        {!data.total && <div className="empty compact">暂无备份记录</div>}
      </div>
      <Pagination page={page} pageSize={20} total={data.total} onChange={setPage} />
      {preview && (
        <Modal label="备份配置" className="dialog diff-dialog" onClose={() => setPreview(null)}>
          <div className="dialog-head">
            <h2>备份配置 #{preview.id}</h2>
            <button className="icon-button" aria-label="关闭" onClick={() => setPreview(null)}>
              <X size={17} />
            </button>
          </div>
          <pre className="config-viewer">{preview.content}</pre>
        </Modal>
      )}
    </>
  )
}
