import { useEffect, useState, type FormEvent } from 'react'
import { KeyRound, Moon, Sun, Trash2 } from 'lucide-react'
import { PageHeading } from '@/components/ui/PageHeading'
import { useFeedback } from '@/components/ui/Feedback'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Modal } from '@/components/ui/Modal'
import { LoadingState, ErrorState } from '@/components/ui/LoadingState'
import { formatDate } from '@/lib/format'
import { browserZone, earliestExpiry, expiryInstant } from '@/utils/datetime'
import type { ApiToken } from '@/types'
import { changePassword } from './api'
import * as api from './full-api'

export function SettingsPage({
  onLogout,
  dark,
  onTheme,
}: {
  onLogout: () => void
  dark: boolean
  onTheme: (value: boolean) => void
}) {
  return (
    <>
      <PageHeading title="系统设置" description="管理账号、安全策略、接口令牌和备份配置" />
      <div className="settings-sections">
        <section className="card settings-card">
          <h2>外观设置</h2>
          <p className="muted">主题保存在当前浏览器。时间按本地时区 {browserZone()} 显示。</p>
          <div className="setting-row">
            <span>显示主题</span>
            <button
              aria-pressed={!dark}
              className={'button ' + (!dark ? 'button-primary' : 'button-outline')}
              onClick={() => onTheme(false)}
            >
              <Sun size={15} />
              浅色
            </button>
            <button
              aria-pressed={dark}
              className={'button ' + (dark ? 'button-primary' : 'button-outline')}
              onClick={() => onTheme(true)}
            >
              <Moon size={15} />
              深色
            </button>
          </div>
        </section>
        <PasswordForm onLogout={onLogout} />
        <TokenSettings />
        <BackupSettings />
      </div>
    </>
  )
}

function PasswordForm({ onLogout }: { onLogout: () => void }) {
  const [oldPassword, setOld] = useState('')
  const [newPassword, setNew] = useState('')
  const [confirm, setConfirm] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const { notify } = useFeedback()
  async function change(e: FormEvent) {
    e.preventDefault()
    if (newPassword !== confirm) {
      setError('两次输入的新密码不一致')
      return
    }
    if (oldPassword === newPassword) {
      setError('新密码不能与旧密码相同')
      return
    }
    if (new TextEncoder().encode(newPassword).length > 72) {
      setError('密码不能超过 72 字节')
      return
    }
    setError('')
    setPending(true)
    try {
      await changePassword({ old_password: oldPassword, new_password: newPassword })
      notify('密码已修改，请使用新密码重新登录')
      onLogout()
    } catch (err) {
      setError(err instanceof Error ? err.message : '密码修改失败')
    } finally {
      setPending(false)
    }
  }
  return (
    <section className="card settings-card">
      <h2>修改密码</h2>
      <form className="stack" onSubmit={change}>
        <label>
          旧密码
          <input
            type="password"
            value={oldPassword}
            onChange={(e) => setOld(e.target.value)}
            autoComplete="current-password"
            required
          />
        </label>
        <div className="form-grid">
          <label>
            新密码
            <input
              type="password"
              value={newPassword}
              onChange={(e) => setNew(e.target.value)}
              autoComplete="new-password"
              placeholder="至少 12 位"
              minLength={12}
              required
            />
          </label>
          <label>
            确认新密码
            <input
              type="password"
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              autoComplete="new-password"
              minLength={12}
              required
            />
          </label>
        </div>
        {error && (
          <div className="alert-error" role="alert">
            {error}
          </div>
        )}
        <div className="setting-row">
          <button className="button button-primary" disabled={pending}>
            修改密码
          </button>
          <span className="muted">保存后请重新登录</span>
        </div>
      </form>
    </section>
  )
}

function TokenSettings() {
  const { notify } = useFeedback()
  const [tokens, setTokens] = useState<ApiToken[]>([])
  const [name, setName] = useState('')
  const [expiry, setExpiry] = useState('')
  const [now, setNow] = useState(Date.now)
  const [secret, setSecret] = useState('')
  const [pending, setPending] = useState(false)
  const [deleting, setDeleting] = useState<ApiToken | null>(null)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [loading, setLoading] = useState(true)
  async function load(signal?: AbortSignal) {
    setLoading(true)
    setLoadError('')
    try {
      const rows = await api.listTokens(signal)
      if (!signal?.aborted) setTokens(rows || [])
    } catch (err) {
      if (!signal?.aborted) setLoadError(err instanceof Error ? err.message : '无法加载令牌')
    } finally {
      if (!signal?.aborted) setLoading(false)
    }
  }
  useEffect(() => {
    const controller = new AbortController()
    void load(controller.signal)
    const tick = () => setNow(Date.now())
    const timer = window.setInterval(tick, 1000)
    document.addEventListener('visibilitychange', tick)
    return () => {
      clearInterval(timer)
      controller.abort()
      document.removeEventListener('visibilitychange', tick)
    }
  }, [])
  async function create(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      setError('请填写令牌名称')
      return
    }
    setPending(true)
    setError('')
    try {
      const token = await api.createToken({ name: name.trim(), expires_at: expiryInstant(expiry) })
      setSecret(token.token || '')
      setName('')
      setExpiry('')
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : '创建令牌失败')
    } finally {
      setPending(false)
    }
  }
  async function remove() {
    if (!deleting) return
    setPending(true)
    try {
      await api.deleteToken(deleting.id)
      notify('令牌已删除')
      await load()
    } catch (err) {
      notify(err instanceof Error ? err.message : '删除令牌失败', 'error')
    } finally {
      setDeleting(null)
      setPending(false)
    }
  }
  return (
    <section className="card settings-card">
      <div className="section-heading">
        <div>
          <h2>接口令牌</h2>
          <p className="muted">
            过期时间使用本地时区 {browserZone()}。令牌只在创建成功时显示一次。
          </p>
        </div>
        <KeyRound size={20} />
      </div>
      <form className="inline-form" onSubmit={create}>
        <input
          value={name}
          placeholder="令牌名称"
          aria-label="令牌名称"
          maxLength={128}
          required
          onChange={(e) => setName(e.target.value)}
        />
        <input
          type="datetime-local"
          min={earliestExpiry(now)}
          value={expiry}
          required
          aria-label="令牌过期时间"
          onChange={(e) => setExpiry(e.target.value)}
        />
        <button className="button button-primary" disabled={pending}>
          创建令牌
        </button>
      </form>
      {error && (
        <div className="alert-error" role="alert">
          {error}
        </div>
      )}
      {loadError ? (
        <ErrorState message={loadError} onRetry={() => void load()} />
      ) : loading ? (
        <LoadingState />
      ) : (
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>名称</th>
                <th>创建时间</th>
                <th>最近使用</th>
                <th>过期时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {tokens.map((token) => (
                <tr key={token.id}>
                  <td>{token.name}</td>
                  <td>{formatDate(token.created_at)}</td>
                  <td>{formatDate(token.last_used_at)}</td>
                  <td>
                    {token.expires_at ? formatDate(token.expires_at) : '长期有效'}{' '}
                    {token.expires_at && Date.parse(token.expires_at) <= now && (
                      <span className="badge danger-badge">已过期</span>
                    )}
                  </td>
                  <td>
                    <button className="link-button danger" onClick={() => setDeleting(token)}>
                      <Trash2 size={14} /> 删除
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {!tokens.length && <div className="empty compact">暂无接口令牌</div>}
        </div>
      )}
      {secret && (
        <Modal label="令牌已创建" onClose={() => setSecret('')}>
          <h2>令牌已创建</h2>
          <p>请立即复制并妥善保存，关闭后将无法再次查看。</p>
          <code className="secret-text">{secret}</code>
          <div className="dialog-actions">
            <button
              className="button button-outline"
              onClick={async (e) => {
                const button = e.currentTarget
                try {
                  await navigator.clipboard.writeText(secret)
                  button.textContent = '已复制'
                } catch {
                  button.textContent = '请手动复制'
                }
              }}
            >
              复制令牌
            </button>
            <button className="button button-primary" onClick={() => setSecret('')}>
              已保存
            </button>
          </div>
        </Modal>
      )}
      {deleting && (
        <ConfirmDialog
          title="删除令牌"
          description={'删除“' + deleting.name + '”后，使用该令牌的请求将失效。'}
          pending={pending}
          onClose={() => setDeleting(null)}
          onConfirm={() => void remove()}
          confirmLabel="删除"
        />
      )}
    </section>
  )
}

const toggles = [
  ['sanitize.enabled', '启用配置脱敏'],
  ['sanitize.mask_passwords', '隐藏密码'],
  ['sanitize.mask_snmp_community', '隐藏 SNMP 团体字'],
  ['sanitize.mask_enable_secret', '隐藏特权密码'],
] as const
const keys = ['backup_interval', ...toggles.map(([key]) => key)]
function BackupSettings() {
  const { notify } = useFeedback()
  const [saved, setSaved] = useState<Record<string, string>>({})
  const [config, setConfig] = useState<Record<string, string>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [saveError, setSaveError] = useState('')
  const [pending, setPending] = useState(false)
  async function load(signal?: AbortSignal) {
    setLoading(true)
    setError('')
    try {
      const rows = await api.listConfigs(signal)
      if (signal?.aborted) return
      const values = Object.fromEntries(
        rows.filter((row) => keys.includes(row.key)).map((row) => [row.key, row.value]),
      )
      if (keys.some((k) => !values[k])) throw new Error('备份策略不完整，请检查服务版本')
      setSaved(values)
      setConfig(values)
    } catch (err) {
      if (!signal?.aborted) setError(err instanceof Error ? err.message : '加载备份策略失败')
    } finally {
      if (!signal?.aborted) setLoading(false)
    }
  }
  useEffect(() => {
    const c = new AbortController()
    void load(c.signal)
    return () => c.abort()
  }, [])
  const changed = keys.filter((key) => saved[key] !== config[key])
  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaveError('')
    setPending(true)
    try {
      const values = Object.fromEntries(changed.map((k) => [k, config[k].trim()]))
      await api.saveConfigs(values)
      const updated = { ...saved, ...values }
      setConfig(updated)
      setSaved(updated)
      notify('系统配置已保存并生效')
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : '保存配置失败')
    } finally {
      setPending(false)
    }
  }
  return (
    <section className="card settings-card">
      <h2>备份和脱敏策略</h2>
      <p className="muted">
        未单独指定间隔的拉取设备使用默认值。脱敏适用于配置查看、差异和偏差导出，Git 中保留原始备份。
      </p>
      {error ? (
        <ErrorState message={error} onRetry={() => void load()} />
      ) : loading ? (
        <LoadingState />
      ) : (
        <form className="form-grid" onSubmit={submit}>
          <label>
            默认备份间隔
            <input
              required
              value={config.backup_interval}
              disabled={pending}
              maxLength={16}
              placeholder="例如 30m、1h、24h"
              onChange={(e) => setConfig({ ...config, backup_interval: e.target.value })}
            />
          </label>
          {toggles.map(([key, label]) => (
            <label key={key}>
              {label}
              <select
                value={config[key]}
                disabled={
                  pending || (key !== 'sanitize.enabled' && config['sanitize.enabled'] !== 'true')
                }
                onChange={(e) => setConfig({ ...config, [key]: e.target.value })}
              >
                <option value="true">开启</option>
                <option value="false">关闭</option>
              </select>
            </label>
          ))}
          {saveError && (
            <div className="alert-error form-full" role="alert">
              {saveError}
            </div>
          )}
          <div className="setting-row form-full">
            <button className="button button-primary" disabled={pending || !changed.length}>
              {pending ? '保存中…' : '保存配置'}
            </button>
          </div>
        </form>
      )}
    </section>
  )
}
