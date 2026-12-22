import { useState, type FormEvent } from 'react'
import { X } from 'lucide-react'
import { Modal } from '@/components/ui/Modal'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import type { Group } from '@/types'
import * as api from './api'

export function GroupManager({
  groups,
  reload,
  onClose,
}: {
  groups: Group[]
  reload: () => Promise<void>
  onClose: () => void
}) {
  const [editing, setEditing] = useState<Group | null>(null)
  const [confirm, setConfirm] = useState<{ action: '删除' | '备份'; group: Group } | null>(null)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  function edit(group: Group | null) {
    setEditing(group)
    setName(group?.name || '')
    setDescription(group?.description || '')
    setError('')
    setMessage('')
  }
  async function run(fn: () => Promise<unknown>, success: string) {
    setPending(true)
    setError('')
    setMessage('')
    try {
      await fn()
      edit(null)
      setMessage(success)
      await reload()
    } catch (err) {
      setError(err instanceof Error ? err.message : '操作失败')
    } finally {
      setConfirm(null)
      setPending(false)
    }
  }
  function submit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError('请填写分组名称')
      return
    }
    void run(
      () => api.saveGroup(name.trim(), description.trim(), editing?.id),
      editing ? '分组已更新' : '分组已创建',
    )
  }
  return (
    <Modal label="分组管理" onClose={onClose} pending={pending}>
      <div className="dialog-head">
        <h2>分组管理</h2>
        <button className="icon-button" aria-label="关闭" disabled={pending} onClick={onClose}>
          <X size={18} />
        </button>
      </div>
      <form className="form-grid" onSubmit={submit}>
        <label>
          分组名称
          <input
            data-initial-focus
            value={name}
            onChange={(e) => setName(e.target.value)}
            maxLength={128}
            required
          />
        </label>
        <label>
          分组描述
          <input
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            maxLength={512}
          />
        </label>
        <div className="dialog-actions">
          {editing && (
            <button
              type="button"
              className="button button-outline"
              disabled={pending}
              onClick={() => edit(null)}
            >
              取消编辑
            </button>
          )}
          <button className="button button-primary" disabled={pending}>
            {editing ? '保存分组' : '新增分组'}
          </button>
        </div>
      </form>
      {error && (
        <p role="alert" className="alert-error">
          {error}
        </p>
      )}
      {message && (
        <p role="status" className="text-success">
          {message}
        </p>
      )}
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>分组</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {groups.map((group) => (
              <tr key={group.id}>
                <td>
                  {group.name}
                  <div className="table-subtext">{group.description}</div>
                </td>
                <td>
                  <div className="row-actions">
                    <button className="link-button" disabled={pending} onClick={() => edit(group)}>
                      编辑
                    </button>
                    <button
                      className="link-button"
                      disabled={pending}
                      onClick={() => setConfirm({ action: '备份', group })}
                    >
                      分组备份
                    </button>
                    <button
                      className="link-button danger"
                      disabled={pending}
                      onClick={() => setConfirm({ action: '删除', group })}
                    >
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!groups.length && <p className="empty compact">暂无分组</p>}
      {confirm && (
        <ConfirmDialog
          title={confirm.action + '分组'}
          confirmLabel={confirm.action}
          pending={pending}
          description={
            confirm.action === '删除'
              ? '确认删除“' + confirm.group.name + '”？'
              : '将为“' + confirm.group.name + '”内所有已启用的拉取设备提交备份。'
          }
          onClose={() => setConfirm(null)}
          onConfirm={() =>
            void run(
              () =>
                confirm.action === '删除'
                  ? api.deleteGroup(confirm.group.id)
                  : api.backupGroup(confirm.group.id),
              confirm.action === '删除' ? '分组已删除' : '分组备份已提交',
            )
          }
        />
      )}
    </Modal>
  )
}
