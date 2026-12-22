import React, { useEffect, useState, useRef } from 'react'
import { Search, Server, X } from 'lucide-react'
import { useFeedback } from '@/components/ui/Feedback'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { ErrorState, LoadingState } from '@/components/ui/LoadingState'
import { PageHeading } from '@/components/ui/PageHeading'
import { Pagination } from '@/components/ui/Pagination'
import { Modal } from '@/components/ui/Modal'
import { useBackupRefresh } from './useBackupRefresh'
import { GroupManager } from './GroupManager'
import { downloadBlob, backupStatus, formatDate } from '@/lib/format'
import * as deviceApi from './api'
import type { Device, DeviceCreateRequest, Group, ImportResult } from '@/types'

export function DeviceList({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [groups, setGroups] = useState<Group[]>([])
  const [group, setGroup] = useState('')
  const [manage, setManage] = useState(false)
  const [result, setResult] = useState<ImportResult | null>(null)
  const requestRef = useRef<AbortController | null>(null)
  const [items, setItems] = useState<Device[]>([])
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Device | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Device | null>(null)
  const [pending, setPending] = useState(false)
  const { notify } = useFeedback()
  const pageSize = 10
  async function loadGroups(signal?: AbortSignal) {
    try {
      const data = await deviceApi.listGroups(signal)
      if (signal?.aborted) return
      setGroups(data.items)
      setGroup((g) => (data.items.some((item) => String(item.id) === g) ? g : ''))
    } catch (err) {
      if (!signal?.aborted) notify(err instanceof Error ? err.message : '分组加载失败', 'error')
    }
  }
  useEffect(() => {
    const c = new AbortController()
    void loadGroups(c.signal)
    return () => c.abort()
  }, [])
  const { waiting, track } = useBackupRefresh(items, () => load(true))
  async function load(silent = false) {
    if (silent && requestRef.current) return
    requestRef.current?.abort()
    const c = new AbortController()
    requestRef.current = c
    if (!silent) setLoading(true)
    setError('')
    try {
      const data = await deviceApi.listDevices(
        {
          page,
          page_size: pageSize,
          search: query.trim() || undefined,
          group_id: group || undefined,
        },
        c.signal,
      )
      if (c.signal.aborted) return
      if (!data.items.length && page > 1) {
        setPage(Math.max(1, Math.ceil(data.total / pageSize)))
        return
      }
      setItems(data.items)
      setTotal(data.total)
    } catch (err) {
      if (!c.signal.aborted) setError(err instanceof Error ? err.message : '设备列表加载失败')
    } finally {
      if (requestRef.current === c) requestRef.current = null
      if (!c.signal.aborted) setLoading(false)
    }
  }
  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 220)
    return () => {
      window.clearTimeout(timer)
      requestRef.current?.abort()
    }
  }, [page, query, group])
  async function run(action: () => Promise<unknown>, success: string) {
    setPending(true)
    try {
      await action()
      notify(success)
      await load()
    } catch (err) {
      notify(err instanceof Error ? err.message : '操作失败', 'error')
    } finally {
      setPending(false)
    }
  }
  async function remove() {
    if (!deleting) return
    await run(() => deviceApi.deleteDevice(deleting.id), '设备已删除')
    setDeleting(null)
  }
  async function handleImport(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0]
    event.target.value = ''
    if (!file) return
    setPending(true)
    try {
      setResult(await deviceApi.importDevices(file))
      await load()
    } catch (err) {
      notify(err instanceof Error ? err.message : '导入失败', 'error')
    } finally {
      setPending(false)
    }
  }
  async function handleExport() {
    try {
      downloadBlob(await deviceApi.exportDevices(), 'devices.csv')
      notify('设备列表已导出')
    } catch (err) {
      notify(err instanceof Error ? err.message : '导出失败', 'error')
    }
  }
  return (
    <>
      <PageHeading
        title="设备管理"
        description="管理网络设备、备份计划和连接状态"
        action={
          <>
            <button className="button button-outline" onClick={() => setManage(true)}>
              分组管理
            </button>
            <button className="button button-primary" onClick={() => setEditing('new')}>
              <Server size={15} />
              添加设备
            </button>
          </>
        }
      />
      {error && <ErrorState message={error} onRetry={() => void load()} />}
      <section className="card">
        <div className="toolbar">
          <div className="search-field">
            <Search size={16} />
            <input
              value={query}
              onChange={(event) => {
                setPage(1)
                setQuery(event.target.value)
              }}
              placeholder="搜索设备名称/IP"
              aria-label="搜索设备名称或 IP"
            />
          </div>
          <select
            className="group-filter"
            aria-label="筛选分组"
            value={group}
            onChange={(e) => {
              setPage(1)
              setGroup(e.target.value)
            }}
          >
            <option value="">全部分组</option>
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>
          <label className="button button-outline file-button">
            导入
            <input type="file" disabled={pending} accept=".csv,text/csv" onChange={handleImport} />
          </label>
          <button className="button button-outline" onClick={handleExport}>
            导出
          </button>
          <button className="button button-ghost" onClick={() => void load()}>
            刷新
          </button>
        </div>
        {loading ? (
          <LoadingState label="正在加载设备" />
        ) : (
          <>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>名称</th>
                    <th>IP 地址</th>
                    <th>厂商</th>
                    <th>型号</th>
                    <th>状态</th>
                    <th>备份状态</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((device) => (
                    <tr key={device.id}>
                      <td>
                        <button
                          className="link-button device-name-link"
                          onClick={() => onNavigate(`/devices/${device.id}`)}
                        >
                          <strong>{device.name}</strong>
                        </button>
                        {device.group_name && (
                          <div className="table-subtext">{device.group_name}</div>
                        )}
                      </td>
                      <td>{device.ip}</td>
                      <td>{device.vendor}</td>
                      <td>{device.model || '-'}</td>
                      <td>
                        <button
                          className={`badge ${device.enabled ? 'success' : 'muted-badge'}`}
                          disabled={pending}
                          onClick={() =>
                            void run(
                              () => deviceApi.setDeviceEnabled(device.id, !device.enabled),
                              device.enabled ? '设备已禁用' : '设备已启用',
                            )
                          }
                        >
                          {device.enabled ? '已启用' : '已禁用'}
                        </button>
                      </td>
                      <td>
                        <span
                          className={`badge ${device.last_backup_status === 'success' ? 'success' : ['failed', 'timeout'].includes(device.last_backup_status) ? 'danger-badge' : 'muted-badge'}`}
                        >
                          {backupStatus[device.last_backup_status] || '未备份'}
                        </span>
                        <div className="table-subtext">
                          {device.last_backup_at
                            ? formatDate(device.last_backup_at)
                            : device.collection_mode === 'sftp_push'
                              ? '设备上传'
                              : device.backup_interval || '默认间隔'}
                        </div>
                      </td>
                      <td>
                        <div className="row-actions">
                          <button className="link-button" onClick={() => setEditing(device)}>
                            编辑
                          </button>
                          <button
                            className="link-button"
                            disabled={
                              pending ||
                              waiting.has(device.id) ||
                              !device.enabled ||
                              device.collection_mode === 'sftp_push' ||
                              device.last_backup_status === 'retrying'
                            }
                            title={
                              device.collection_mode === 'sftp_push'
                                ? 'SFTP 设备由设备主动上传'
                                : undefined
                            }
                            onClick={() =>
                              void run(async () => {
                                await deviceApi.triggerBackup(device.id)
                                track(device)
                              }, '备份任务已触发')
                            }
                          >
                            {waiting.has(device.id) ? '已提交' : '备份'}
                          </button>
                          <button
                            className="link-button danger"
                            onClick={() => setDeleting(device)}
                          >
                            删除
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!items.length && (
                <div className="empty compact">
                  <Server size={32} />
                  <strong>暂无设备</strong>
                  <span>{query ? '没有匹配的设备' : '添加第一台网络设备开始管理'}</span>
                </div>
              )}
            </div>
            <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />
          </>
        )}
      </section>
      {manage && (
        <GroupManager
          groups={groups}
          onClose={() => setManage(false)}
          reload={async () => {
            await loadGroups()
            await load()
          }}
        />
      )}
      {result && (
        <Modal label="导入结果" onClose={() => setResult(null)}>
          <div className="dialog-head">
            <h2>导入结果</h2>
            <button className="icon-button" aria-label="关闭" onClick={() => setResult(null)}>
              <X size={17} />
            </button>
          </div>
          <p>
            共 {result.total} 台，成功 {result.success} 台，失败 {result.failed} 台
          </p>
          {result.errors?.map((row) => (
            <p key={row.row} className="alert-error">
              第 {row.row} 行 {row.name} {row.reason}
            </p>
          ))}
          <div className="dialog-actions">
            <button className="button button-primary" onClick={() => setResult(null)}>
              完成
            </button>
          </div>
        </Modal>
      )}
      {editing !== null && (
        <DeviceDialog
          groups={groups}
          selectedGroup={Number(group)}
          device={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            const isNew = editing === 'new'
            setEditing(null)
            notify(isNew ? '设备已添加' : '设备已更新')
            void load()
          }}
        />
      )}
      {deleting && (
        <ConfirmDialog
          title="删除设备"
          description={`确定删除“${deleting.name}”吗？删除后无法恢复。`}
          confirmLabel="删除"
          pending={pending}
          onConfirm={() => void remove()}
          onClose={() => setDeleting(null)}
        />
      )}
    </>
  )
}

function DeviceDialog({
  groups,
  selectedGroup,
  device,
  onClose,
  onSaved,
}: {
  groups: Group[]
  selectedGroup: number
  device?: Device
  onClose: () => void
  onSaved: () => void
}) {
  const [form, setForm] = useState<DeviceCreateRequest>({
    name: device?.name || '',
    ip: device?.ip || '',
    vendor: device?.vendor || 'cisco',
    model: device?.model || 'ios',
    protocol: device?.protocol || 'ssh',
    port: device?.port || 22,
    username: device?.username || '',
    password: '',
    enabled: device?.enabled ?? true,
    group_id: device ? device.group_id || 0 : selectedGroup,
    backup_interval: device?.backup_interval || '',
    ssh_key: '',
    enable_password: '',
    collection_mode: device?.collection_mode || 'pull',
  })
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const update = (key: keyof DeviceCreateRequest, value: string | number | undefined) =>
    setForm((current) => ({ ...current, [key]: value }))
  async function submit(event: React.FormEvent) {
    event.preventDefault()
    setPending(true)
    setError('')
    const payload = {
      ...form,
      name: form.name.trim(),
      ip: form.ip.trim(),
      username: form.username.trim(),
      backup_interval: form.backup_interval?.trim(),
    }
    if (!device && !payload.group_id) delete payload.group_id
    if (payload.collection_mode === 'sftp_push') {
      payload.username = ''
      payload.backup_interval = ''
      delete payload.password
      delete payload.enable_password
      delete payload.ssh_key
    }
    if (!payload.ssh_key || payload.protocol !== 'ssh') delete payload.ssh_key
    if (!payload.enable_password) delete payload.enable_password
    if (!payload.password) delete payload.password
    try {
      if (device) await deviceApi.updateDevice(device.id, payload)
      else await deviceApi.createDevice(payload)
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败')
    } finally {
      setPending(false)
    }
  }
  const modelOptions =
    form.vendor === 'cisco'
      ? [['ios', 'IOS']]
      : form.vendor === 'huawei'
        ? [['vrp', 'VRP']]
        : form.vendor === 'h3c'
          ? [['comware', 'Comware']]
          : [['rg-os', 'RG-OS']]
  return (
    <Modal label={device ? '编辑设备' : '添加设备'} onClose={onClose} pending={pending}>
      <div className="dialog-head">
        <h2 id="device-dialog-title">{device ? '编辑设备' : '添加设备'}</h2>
        <button className="icon-button" onClick={onClose} disabled={pending} aria-label="关闭">
          <X size={17} />
        </button>
      </div>
      <form className="form-grid" onSubmit={submit}>
        <label>
          设备名称
          <input
            data-initial-focus
            value={form.name}
            maxLength={128}
            onChange={(event) => update('name', event.target.value)}
            required
            placeholder="例如：核心交换机"
          />
        </label>
        <label>
          IP 地址
          <input
            value={form.ip}
            onChange={(event) => update('ip', event.target.value)}
            required
            placeholder="例如：10.0.0.1"
            inputMode="decimal"
          />
        </label>
        <label>
          厂商
          <select
            value={form.vendor}
            onChange={(event) => {
              const vendor = event.target.value as DeviceCreateRequest['vendor']
              update('vendor', vendor)
              update(
                'model',
                vendor === 'cisco'
                  ? 'ios'
                  : vendor === 'huawei'
                    ? 'vrp'
                    : vendor === 'h3c'
                      ? 'comware'
                      : 'rg-os',
              )
            }}
          >
            <option value="cisco">Cisco</option>
            <option value="huawei">Huawei</option>
            <option value="h3c">H3C</option>
            <option value="ruijie">Ruijie</option>
          </select>
        </label>
        <label>
          型号
          <select value={form.model} onChange={(event) => update('model', event.target.value)}>
            {!modelOptions.some(([value]) => value === form.model) && (
              <option value={form.model}>{form.model}</option>
            )}
            {modelOptions.map(([value, label]) => (
              <option value={value} key={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label>
          所属分组
          <select
            value={form.group_id}
            onChange={(e) => update('group_id', Number(e.target.value))}
          >
            <option value={0}>未分组</option>
            {groups.map((g) => (
              <option value={g.id} key={g.id}>
                {g.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          采集模式
          <select
            value={form.collection_mode}
            onChange={(e) => update('collection_mode', e.target.value)}
          >
            <option value="pull">平台拉取</option>
            <option value="sftp_push">设备 SFTP 上传</option>
          </select>
        </label>
        {form.collection_mode === 'pull' ? (
          <>
            <label>
              连接协议
              <select
                value={form.protocol}
                onChange={(e) => {
                  const v = e.target.value as DeviceCreateRequest['protocol']
                  update('protocol', v)
                  if (form.port === 22 || form.port === 23) update('port', v === 'ssh' ? 22 : 23)
                }}
              >
                <option value="ssh">SSH</option>
                <option value="telnet">Telnet</option>
              </select>
            </label>
            <label>
              端口
              <input
                type="number"
                required
                min={1}
                max={65535}
                value={form.port || ''}
                onChange={(e) => update('port', Number(e.target.value))}
              />
            </label>
            <label>
              用户名
              <input
                value={form.username}
                maxLength={64}
                required
                onChange={(e) => update('username', e.target.value)}
              />
            </label>
            <label>
              密码
              <input
                type="password"
                autoComplete="new-password"
                value={form.password || ''}
                required={!device && !(form.protocol === 'ssh' && form.ssh_key)}
                onChange={(e) => update('password', e.target.value)}
                placeholder={
                  device
                    ? '留空则保持不变'
                    : form.protocol === 'ssh'
                      ? '密码或 SSH 私钥二选一'
                      : '请输入密码'
                }
              />
            </label>
            <label>
              备份间隔
              <input
                value={form.backup_interval}
                maxLength={16}
                onChange={(e) => update('backup_interval', e.target.value)}
                placeholder="留空使用默认值，例如 1h"
              />
            </label>
            <label>
              特权密码
              <input
                type="password"
                autoComplete="new-password"
                value={form.enable_password}
                placeholder={device ? '留空则保持不变' : '选填'}
                onChange={(e) => update('enable_password', e.target.value)}
              />
            </label>
            {form.protocol === 'ssh' && (
              <details className="form-full">
                <summary>SSH 私钥</summary>
                <label>
                  SSH 私钥
                  <textarea
                    value={form.ssh_key}
                    rows={4}
                    autoComplete="off"
                    placeholder={device ? '留空则保持不变' : '粘贴私钥，使用密码时留空'}
                    onChange={(e) => update('ssh_key', e.target.value)}
                  />
                </label>
              </details>
            )}
          </>
        ) : (
          <p className="form-full muted">保存后，请在设备详情的「SFTP 上传」中创建上传账号。</p>
        )}
        <label className="check-line form-full">
          <input
            type="checkbox"
            checked={form.enabled}
            onChange={(e) => setForm({ ...form, enabled: e.target.checked })}
          />
          启用设备
        </label>
        {error && (
          <div className="alert-error form-full" role="alert">
            {error}
          </div>
        )}
        <div className="dialog-actions">
          <button
            type="button"
            className="button button-outline"
            onClick={onClose}
            disabled={pending}
          >
            取消
          </button>
          <button className="button button-primary" disabled={pending}>
            {pending ? '保存中...' : '保存'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
