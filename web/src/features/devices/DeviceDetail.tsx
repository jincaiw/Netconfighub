import { useCallback, useState } from 'react'
import { ChevronLeft, Download, RefreshCw, ShieldCheck, X } from 'lucide-react'
import { useFeedback } from '@/components/ui/Feedback'
import { ErrorState, LoadingState } from '@/components/ui/LoadingState'
import { PageHeading } from '@/components/ui/PageHeading'
import { formatDate } from '@/lib/format'
import * as deviceApi from './api'
import * as detailApi from './detail-api'
import { Modal } from '@/components/ui/Modal'
import { Pagination } from '@/components/ui/Pagination'
import { ApiError } from '@/lib/api-client'
import { TaskHistory } from './TaskHistory'
import { SftpPanel } from './SftpPanel'
import { useDetailData } from './useDetailData'
import type { DiffResult } from '@/types'

const vendorLabels: Record<string, string> = {
  cisco: '思科',
  h3c: '华三',
  huawei: '华为',
  ruijie: '锐捷',
}
export function DeviceDetail({
  deviceId,
  onNavigate,
}: {
  deviceId: number
  onNavigate: (path: string) => void
}) {
  const query = useCallback(async () => {
    if (!Number.isSafeInteger(deviceId) || deviceId <= 0) throw new Error('设备 ID 无效')
    return detailApi.getDevice(deviceId)
  }, [deviceId])
  const { data: device, error, refresh: loadDevice } = useDetailData(query, 30000)
  const { notify } = useFeedback()
  const [tab, setTab] = useState('latest')
  const [generation, setGeneration] = useState(0)
  const [busy, setBusy] = useState(false)
  const pullable = device?.collection_mode !== 'sftp_push'
  async function toggle() {
    if (!device) return
    setBusy(true)
    try {
      await deviceApi.setDeviceEnabled(device.id, !device.enabled)
      notify(device.enabled ? '设备已禁用' : '设备已启用')
      loadDevice()
    } catch (err) {
      notify(err instanceof Error ? err.message : '更新失败', 'error')
    } finally {
      setBusy(false)
    }
  }
  async function backup() {
    if (!device) return
    setBusy(true)
    try {
      await deviceApi.triggerBackup(device.id)
      notify('备份任务已触发')
      setGeneration((n) => n + 1)
      setTab('tasks')
    } catch (err) {
      notify(err instanceof Error ? err.message : '备份触发失败', 'error')
    } finally {
      setBusy(false)
    }
  }
  if (!error && !device) return <LoadingState label="正在加载设备详情" />
  if (error || !device)
    return (
      <>
        <PageHeading
          title="设备详情"
          description=""
          action={
            <button className="button button-outline" onClick={() => onNavigate('/devices')}>
              <ChevronLeft size={15} />
              返回设备列表
            </button>
          }
        />
        <ErrorState message={error || '设备不存在'} onRetry={() => void loadDevice()} />
      </>
    )
  return (
    <>
      <PageHeading
        title={device.name}
        description={`${vendorLabels[device.vendor] || device.vendor} · ${device.ip}`}
        action={
          <div className="page-heading-actions">
            <button className="button button-outline" disabled={busy} onClick={() => void toggle()}>
              {device.enabled ? '禁用设备' : '启用设备'}
            </button>
            <button
              className="button button-primary"
              disabled={
                busy || !pullable || !device.enabled || device.last_backup_status === 'retrying'
              }
              title={
                !pullable
                  ? 'SFTP 主动上传设备不支持平台拉取'
                  : !device.enabled
                    ? '请先启用设备'
                    : device.last_backup_status === 'retrying'
                      ? '正在等待自动重试'
                      : undefined
              }
              onClick={() => void backup()}
            >
              <RefreshCw size={15} />
              触发备份
            </button>
            <button className="button button-ghost" onClick={() => onNavigate('/devices')}>
              <ChevronLeft size={15} />
              返回
            </button>
          </div>
        }
      />
      <section className="card detail-summary">
        <div>
          <span>{pullable ? '连接协议' : '上传协议'}</span>
          <strong>{pullable ? device.protocol.toUpperCase() + ':' + device.port : 'SFTP'}</strong>
        </div>
        <div>
          <span>采集方式</span>
          <strong>{pullable ? '平台拉取' : 'SFTP 主动上传'}</strong>
        </div>
        <div>
          <span>状态</span>
          <strong className={device.enabled ? 'text-success' : 'muted'}>
            {device.enabled ? '已启用' : '已禁用'}
          </strong>
        </div>
        <div>
          <span>最近备份</span>
          <strong>{formatDate(device.last_backup_at)}</strong>
        </div>
      </section>
      <section className="card detail-card">
        <div className="tabs" role="tablist">
          {[
            ['latest', '最新配置'],
            ['tasks', '备份记录'],
            ['history', '历史版本'],
            ['deviations', '基线偏差'],
            ...(device.collection_mode === 'sftp_push' ? [['sftp', 'SFTP 上传']] : []),
          ].map(([value, label]) => (
            <button
              key={value}
              role="tab"
              aria-selected={tab === value}
              className={tab === value ? 'active' : ''}
              onClick={() => setTab(value)}
            >
              {label}
            </button>
          ))}
        </div>

        {tab === 'latest' && <Latest deviceId={deviceId} />}
        {tab === 'tasks' && (
          <TaskHistory key={generation} deviceId={deviceId} onUpdate={loadDevice} />
        )}
        {tab === 'history' && <History deviceId={deviceId} />}
        {tab === 'deviations' && <Deviations deviceId={deviceId} />}
        {tab === 'sftp' && <SftpPanel deviceId={deviceId} onUpdate={loadDevice} />}
      </section>
    </>
  )
}

function Latest({ deviceId }: { deviceId: number }) {
  const query = useCallback(async () => {
    try {
      return await detailApi.getDeviceConfig(deviceId)
    } catch (err) {
      if (err instanceof ApiError && err.status === 404 && err.message.includes('暂无'))
        return { content: '' }
      throw err
    }
  }, [deviceId])
  const { data, error, refresh } = useDetailData(query)
  if (error) return <ErrorState message={error} onRetry={refresh} />
  if (!data) return <LoadingState />
  return data.content ? (
    <pre className="config-viewer">{data.content}</pre>
  ) : (
    <div className="empty compact">暂无配置数据</div>
  )
}

function History({ deviceId }: { deviceId: number }) {
  const query = useCallback(async () => {
    try {
      return (await detailApi.getDeviceVersions(deviceId)) || []
    } catch (err) {
      if (err instanceof ApiError && err.status === 404 && err.message.includes('暂无')) return []
      throw err
    }
  }, [deviceId])
  const { data: versions, error, refresh } = useDetailData(query)
  const [selectedFrom, setSelectedFrom] = useState('')
  const [selectedTo, setSelectedTo] = useState('')
  const [diff, setDiff] = useState<DiffResult | null>(null)
  const [diffOpen, setDiffOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const { notify } = useFeedback()
  async function download() {
    setBusy(true)
    try {
      await detailApi.downloadDiff(deviceId, selectedFrom, selectedTo)
    } catch {
      notify('差异下载失败，请重新比对', 'error')
    } finally {
      setBusy(false)
    }
  }
  async function compare() {
    if (!selectedFrom || !selectedTo || selectedFrom === selectedTo) return
    setBusy(true)
    try {
      const result = await detailApi.getConfigDiff(deviceId, selectedFrom, selectedTo)
      setDiff(result)
      setDiffOpen(true)
    } catch (err) {
      notify(err instanceof Error ? err.message : '配置比对失败', 'error')
    } finally {
      setBusy(false)
    }
  }

  if (error) return <ErrorState message={error} onRetry={refresh} />
  if (!versions) return <LoadingState />
  return (
    <>
      <div className="compare-toolbar">
        <select
          aria-label="源版本"
          value={selectedFrom}
          onChange={(event) => setSelectedFrom(event.target.value)}
        >
          <option value="">选择源版本</option>
          {versions.map((item) => (
            <option value={item.hash} key={item.hash}>
              {item.hash.slice(0, 8)} · {formatDate(item.date)}
            </option>
          ))}
        </select>
        <select
          aria-label="目标版本"
          value={selectedTo}
          onChange={(event) => setSelectedTo(event.target.value)}
        >
          <option value="">选择目标版本</option>
          {versions.map((item) => (
            <option value={item.hash} key={item.hash}>
              {item.hash.slice(0, 8)} · {formatDate(item.date)}
            </option>
          ))}
        </select>
        <button
          className="button button-primary"
          disabled={busy || !selectedFrom || !selectedTo || selectedFrom === selectedTo}
          onClick={() => void compare()}
        >
          比对
        </button>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Hash</th>
              <th>提交信息</th>
              <th>作者</th>
              <th>日期</th>
            </tr>
          </thead>
          <tbody>
            {versions.map((item) => (
              <tr key={item.hash}>
                <td>
                  <code>{item.hash.slice(0, 12)}</code>
                </td>
                <td>{item.message}</td>
                <td>{item.author}</td>
                <td>{formatDate(item.date)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!versions.length && <div className="empty compact">暂无配置版本</div>}

      {diffOpen && (
        <Modal
          label="配置比对结果"
          className="dialog diff-dialog"
          onClose={() => setDiffOpen(false)}
        >
          <div className="dialog-head">
            <h2>配置比对结果</h2>
            <button className="icon-button" aria-label="关闭" onClick={() => setDiffOpen(false)}>
              <X size={17} />
            </button>
          </div>
          {diff ? (
            <>
              <p className="muted">
                新增 {diff.added_lines} 行，删除 {diff.removed_lines} 行
              </p>
              <pre className="diff-viewer">{diff.diff_content || '无差异'}</pre>
            </>
          ) : (
            <div className="empty compact">无差异</div>
          )}

          {diff?.diff_content && (
            <div className="dialog-actions">
              <button
                className="button button-outline"
                disabled={busy}
                onClick={() => void download()}
              >
                <Download size={15} />
                下载差异
              </button>
            </div>
          )}
        </Modal>
      )}
    </>
  )
}

function Deviations({ deviceId }: { deviceId: number }) {
  const [page, setPage] = useState(1)
  const [busy, setBusy] = useState(false)
  const { notify } = useFeedback()
  const query = useCallback(
    () => detailApi.getDeviceDeviations(deviceId, { page, page_size: 20 }),
    [deviceId, page],
  )
  const { data, error, refresh } = useDetailData(query)
  async function download() {
    setBusy(true)
    try {
      await detailApi.exportDeviations(deviceId)
    } catch {
      notify('偏差导出失败，请稍后重试', 'error')
    } finally {
      setBusy(false)
    }
  }
  if (error) return <ErrorState message={error} onRetry={refresh} />
  if (!data) return <LoadingState />
  const deviations = data.items || []
  return (
    <>
      {data.total > 0 && (
        <div className="section-heading">
          <span className="muted">共 {data.total} 条偏差</span>
          <button className="button button-outline" disabled={busy} onClick={() => void download()}>
            <Download size={15} />
            导出偏差
          </button>
        </div>
      )}
      <div className="deviation-list">
        {deviations.map((item) => (
          <article className="deviation-item" key={item.id}>
            <pre>{item.diff_content}</pre>
            <small>检测时间 {formatDate(item.detected_at)}</small>
          </article>
        ))}
        {!deviations.length && (
          <div className="empty compact">
            <ShieldCheck size={30} />
            暂无基线偏差
          </div>
        )}
      </div>
      <Pagination page={page} pageSize={20} total={data.total} onChange={setPage} />
    </>
  )
}
