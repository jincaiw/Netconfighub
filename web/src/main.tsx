import React, { useEffect, useMemo, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Activity,
  AlertTriangle,
  Bell,
  CheckCircle2,
  PanelLeft,
  FileText,
  LogIn,
  LogOut,
  Menu,
  Moon,
  Search,
  Server,
  Settings,
  ShieldCheck,
  Sun,
  X,
} from 'lucide-react'
import './styles/react-shadcn.css'
import { apiClient, request } from './lib/api-client'
import { formatBackupMessage, formatDate } from './lib/format'
import { routes, routeForPath, type RouteConfig } from './components/layout/navigation'
import { ErrorState, LoadingState } from './components/ui/LoadingState'
import { PageHeading } from './components/ui/PageHeading'
import { Modal } from './components/ui/Modal'
import { browserZone } from './utils/datetime'
import { ConfirmDialog } from './components/ui/ConfirmDialog'
import { Pagination } from './components/ui/Pagination'
import { FeedbackProvider, useFeedback } from './components/ui/Feedback'
import * as deviceApi from './features/devices/api'
import * as alertApi from './features/alerts/api'
import * as dashboardApi from './features/dashboard/api'
import * as baselineApi from './features/baselines/api'
import * as auditApi from './features/audit/api'
import * as failedApi from './features/failed/api'
import { useBackupRefresh } from './features/devices/useBackupRefresh'
import { DeviceList } from './features/devices/DeviceList'
import { SettingsPage } from './features/settings/SettingsPage'
import { DeviceDetail } from './features/devices/DeviceDetail'
import type { Alert, AuditLog, Baseline, Device } from './types'
import {
  getToken,
  getTokenExpiry,
  getUsername,
  isTokenExpired,
  removeToken,
  setToken,
  setTokenExpiry,
  setUsername as persistUsername,
} from './utils/token'

function Login({ onLogin }: { onLogin: () => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const { notify } = useFeedback()
  async function submit(event: React.FormEvent) {
    event.preventDefault()
    setError('')
    setPending(true)
    try {
      const data = await request<{ token: string; expires_at?: string }>({
        method: 'POST',
        url: '/auth/login',
        data: { username, password },
      })
      setToken(data.token)
      persistUsername(username)
      if (data.expires_at) setTokenExpiry(data.expires_at)
      onLogin()
    } catch (err) {
      const message = err instanceof Error ? err.message : '登录失败'
      setError(message)
      notify(message, 'error')
    } finally {
      setPending(false)
    }
  }
  return (
    <main className="auth-page">
      <section className="auth-card">
        <div className="brand-mark">
          <Activity size={20} />
        </div>
        <h1>登录管理控制台</h1>
        <p>使用管理员账户继续</p>
        <form onSubmit={submit} className="stack">
          <label>
            用户名
            <input
              value={username}
              onChange={(event) => setUsername(event.target.value)}
              placeholder="请输入用户名"
              autoComplete="username"
              required
            />
          </label>
          <label>
            密码
            <input
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              type="password"
              placeholder="请输入密码"
              autoComplete="current-password"
              required
            />
          </label>
          {error && (
            <div className="alert-error" role="alert">
              {error}
            </div>
          )}
          <button className="button button-primary" type="submit" disabled={pending}>
            {pending ? (
              '登录中...'
            ) : (
              <>
                <LogIn size={15} />
                登录
              </>
            )}
          </button>
        </form>
      </section>
    </main>
  )
}

function Shell({
  path,
  onNavigate,
  onLogout,
}: {
  path: string
  onNavigate: (path: string) => void
  onLogout: () => void
}) {
  const [collapsed, setCollapsed] = useState(false)
  const [mobileOpen, setMobileOpen] = useState(false)
  const [commandOpen, setCommandOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [dark, setDark] = useState(() => document.documentElement.classList.contains('dark'))
  const [mobile, setMobile] = useState(() => matchMedia('(max-width: 900px)').matches)
  const menuButton = useRef<HTMLButtonElement>(null)
  const sidebarRef = useRef<HTMLElement>(null)
  const mainRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const media = matchMedia('(max-width: 900px)')
    const change = () => {
      setMobile(media.matches)
      setMobileOpen(false)
    }
    media.addEventListener('change', change)
    return () => media.removeEventListener('change', change)
  }, [])
  useEffect(() => {
    const sidebar = sidebarRef.current!
    const main = mainRef.current!
    sidebar.inert = mobile && !mobileOpen
    main.inert = mobileOpen
    if (!mobileOpen) return
    const trigger = menuButton.current
    sidebar.querySelector<HTMLButtonElement>('.mobile-close')?.focus()
    return () => {
      main.inert = false
      trigger?.focus()
    }
  }, [mobile, mobileOpen])
  useEffect(() => {
    setMobileOpen(false)
    setCommandOpen(false)
    setQuery('')
  }, [path])
  const current =
    routeForPath(path) ||
    (path.startsWith('/devices/') ? { ...routes[1], label: '设备详情' } : routes[0])
  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark)
  }, [dark])
  function switchTheme(mode: boolean) {
    setDark(mode)
    localStorage.setItem('nch-theme-mode', mode ? 'dark' : 'light')
  }
  useEffect(() => {
    const system = matchMedia('(prefers-color-scheme: dark)')
    const sync = () => {
      const v = localStorage.getItem('nch-theme-mode')
      setDark(v === 'dark' || (v !== 'light' && system.matches))
    }
    system.addEventListener('change', sync)
    window.addEventListener('storage', sync)
    return () => {
      system.removeEventListener('change', sync)
      window.removeEventListener('storage', sync)
    }
  }, [])
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        if (document.querySelector('dialog[open]:not(.command)')) return
        setMobileOpen(false)
        setQuery('')
        setCommandOpen((open) => !open)
      }
      if (event.key === 'Escape') {
        setQuery('')
        setMobileOpen(false)
      }
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [])
  const filtered = useMemo(() => {
    const value = query.trim().toLowerCase()
    return value
      ? routes.filter((item) => `${item.label} ${item.description}`.toLowerCase().includes(value))
      : routes
  }, [query])
  function navigate(next: string) {
    onNavigate(next)
    setCommandOpen(false)
    setMobileOpen(false)
    setQuery('')
  }
  const username = getUsername() || 'admin'
  const compactSidebar = collapsed && !mobile
  return (
    <div className="app-shell">
      <aside
        ref={sidebarRef}
        id="app-navigation"
        aria-label="侧栏"
        aria-hidden={mobile && !mobileOpen}
        className={`sidebar ${compactSidebar ? 'sidebar-collapsed' : ''} ${mobileOpen ? 'sidebar-mobile-open' : ''}`}
      >
        <div className="brand">
          <span className="brand-mark" title="NetConfigHub" aria-label="NetConfigHub">
            <Activity size={18} />
          </span>
          {!compactSidebar && (
            <span>
              <strong>NetConfigHub</strong>
              <small>设备配置管理平台</small>
            </span>
          )}
          <button
            className="icon-button mobile-close"
            onClick={() => setMobileOpen(false)}
            aria-label="关闭导航"
          >
            <X size={17} />
          </button>
        </div>
        <nav aria-label="主导航">
          {routes.map((item) => (
            <NavItem
              item={item}
              active={
                path === item.path || (item.path === '/devices' && path.startsWith('/devices/'))
              }
              collapsed={compactSidebar}
              onNavigate={navigate}
              key={item.path}
            />
          ))}
        </nav>
        <div className="user-block">
          <span className="avatar" title={username}>
            {username.slice(0, 2).toUpperCase()}
          </span>
          {!compactSidebar && (
            <span>
              <strong>{username}</strong>
              <small>NetConfigHub 管理员</small>
            </span>
          )}
          {!compactSidebar && (
            <button className="icon-button" onClick={onLogout} aria-label="退出登录">
              <LogOut size={16} />
            </button>
          )}
        </div>
      </aside>
      {mobileOpen && (
        <button
          className="mobile-backdrop"
          aria-hidden="true"
          tabIndex={-1}
          onClick={() => setMobileOpen(false)}
        />
      )}
      <div className="main" ref={mainRef}>
        <header className="topbar">
          <div className="topbar-left">
            <button
              className="icon-button mobile-menu"
              ref={menuButton}
              aria-controls="app-navigation"
              aria-expanded={mobileOpen}
              onClick={() => setMobileOpen(true)}
              aria-label="打开导航"
            >
              <Menu size={19} />
            </button>
            <button
              className="icon-button desktop-menu"
              onClick={() => setCollapsed((value) => !value)}
              aria-label={collapsed ? '展开侧栏' : '折叠侧栏'}
              aria-expanded={!collapsed}
              aria-controls="app-navigation"
            >
              <PanelLeft size={18} />
            </button>
            <span className="divider" />
            <strong>{current.label}</strong>
          </div>
          <div className="topbar-actions">
            <button
              className="search-trigger"
              aria-label="快速跳转"
              aria-haspopup="dialog"
              onClick={() => {
                setQuery('')
                setCommandOpen(true)
              }}
            >
              <Search size={15} />
              <span>快速跳转</span>
              <kbd>{/Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl K'}</kbd>
            </button>
            <button
              className="icon-button"
              onClick={() => switchTheme(!dark)}
              aria-label={dark ? '切换浅色主题' : '切换深色主题'}
            >
              {dark ? <Sun size={18} /> : <Moon size={18} />}
            </button>
            <span className="top-user">{username}</span>
            <button className="button button-ghost danger logout-button" onClick={onLogout}>
              <LogOut size={15} />
              退出
            </button>
          </div>
        </header>
        <main className="content">
          <RouterPage
            key={path}
            path={path}
            onNavigate={onNavigate}
            dark={dark}
            onTheme={switchTheme}
          />
        </main>
      </div>
      {commandOpen && (
        <CommandMenu
          query={query}
          setQuery={setQuery}
          items={filtered}
          onNavigate={navigate}
          onClose={() => setCommandOpen(false)}
        />
      )}
    </div>
  )
}

function NavItem({
  item,
  active,
  collapsed,
  onNavigate,
}: {
  item: RouteConfig
  active: boolean
  collapsed: boolean
  onNavigate: (path: string) => void
}) {
  return (
    <button
      className={`nav-item ${active ? 'active' : ''}`}
      onClick={() => onNavigate(item.path)}
      aria-label={item.label}
      title={collapsed ? item.label : undefined}
      aria-current={active ? 'page' : undefined}
    >
      <item.icon size={17} />
      {!collapsed && item.label}
    </button>
  )
}
function CommandMenu({
  query,
  setQuery,
  items,
  onNavigate,
  onClose,
}: {
  query: string
  setQuery: (value: string) => void
  items: RouteConfig[]
  onNavigate: (path: string) => void
  onClose: () => void
}) {
  const [active, setActive] = useState(0)
  const list = useRef<HTMLDivElement>(null)
  useEffect(() => {
    list.current?.children[active]?.scrollIntoView({ block: 'nearest' })
  }, [active])
  return (
    <Modal label="全局搜索" className="command" onClose={onClose}>
      <div className="command-input">
        <Search size={18} />
        <input
          data-initial-focus
          value={query}
          placeholder="搜索页面…"
          aria-label="搜索页面"
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || !items.length) return
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault()
              setActive((i) => (i + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length)
            } else if (e.key === 'Enter' && items[active]) {
              e.preventDefault()
              onNavigate(items[active].path)
            }
          }}
        />
        <button className="icon-button" aria-label="关闭搜索" onClick={onClose}>
          <X size={17} />
        </button>
      </div>
      <div className="command-list" ref={list}>
        {items.map((item, i) => (
          <button
            className={'command-item' + (i === active ? ' selected' : '')}
            key={item.path}
            onMouseMove={() => setActive(i)}
            onFocus={() => setActive(i)}
            onClick={() => onNavigate(item.path)}
          >
            <item.icon size={17} />
            <span>
              <strong>{item.label}</strong>
              <small>{item.description}</small>
            </span>
            {i === active && <kbd aria-hidden="true">↵</kbd>}
          </button>
        ))}
        {!items.length && (
          <div role="status" className="empty compact">
            没有匹配的页面
          </div>
        )}
      </div>
      <footer>
        <kbd>↑ ↓</kbd> 选择 <kbd>Enter</kbd> 跳转 <kbd>Esc</kbd> 关闭
      </footer>
    </Modal>
  )
}

function RouterPage({
  path,
  onNavigate,
  dark,
  onTheme,
}: {
  path: string
  onNavigate: (path: string) => void
  dark: boolean
  onTheme: (dark: boolean) => void
}) {
  if (path === '/devices') return <DeviceList onNavigate={onNavigate} />
  if (/^\/devices\/[1-9]\d*$/.test(path))
    return <DeviceDetail deviceId={Number(path.split('/')[2])} onNavigate={onNavigate} />
  if (path === '/alerts') return <Alerts />
  if (path === '/baselines') return <Baselines />
  if (path === '/audit-logs') return <AuditLogs />
  if (path === '/failed') return <FailedDevices onNavigate={onNavigate} />
  if (path === '/settings')
    return (
      <SettingsPage
        dark={dark}
        onTheme={onTheme}
        onLogout={() => {
          removeToken()
          window.dispatchEvent(new Event('nch-session-changed'))
        }}
      />
    )
  if (path === '/dashboard') return <Dashboard onNavigate={onNavigate} />
  return <NotFound onNavigate={onNavigate} />
}

function Dashboard({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [stats, setStats] = useState({
    devices: 0,
    failed: 0,
    alerts: 0,
    successRate: null as number | null,
  })
  const [trend, setTrend] = useState<{ label: string; success: number; failed: number }[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const { notify } = useFeedback()
  const requestRef = useRef<AbortController | null>(null)
  const [zone, setZone] = useState(browserZone)
  async function load(silent = false) {
    requestRef.current?.abort()
    const controller = new AbortController()
    requestRef.current = controller
    setZone(browserZone())
    if (!silent) setLoading(true)
    setError('')
    try {
      const [devices, failed, alerts, history] = await Promise.all([
        dashboardApi.dashboardDevices(controller.signal),
        dashboardApi.dashboardFailed(controller.signal),
        dashboardApi.dashboardAlerts(controller.signal),
        dashboardApi.backupSummary(controller.signal),
      ])
      if (controller.signal.aborted) return
      const success = history.reduce((sum, day) => sum + day.success, 0)
      const completed = history.reduce((sum, day) => sum + day.success + day.failed, 0)
      const successRate = completed ? Math.round((success / completed) * 100) : null
      const days = history.slice(-7).map((day) => {
        const [, month, date] = day.date.split('-')
        return { ...day, label: Number(month) + '/' + Number(date) }
      })
      setStats({ devices: devices.total, failed: failed.total, alerts: alerts.count, successRate })
      setTrend(days)
    } catch (err) {
      if (!controller.signal.aborted) {
        const message = err instanceof Error ? err.message : '仪表盘数据加载失败'
        setError(message)
        notify(message, 'error')
      }
    } finally {
      if (!controller.signal.aborted) setLoading(false)
    }
  }
  useEffect(() => {
    void load()
    let timer: number
    const next = () => {
      const now = new Date()
      const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
      timer = window.setTimeout(
        () => {
          if (!document.hidden) void load(true)
          next()
        },
        Math.min(60000, midnight.getTime() - now.getTime() + 100),
      )
    }
    next()
    const visible = () => {
      if (!document.hidden) void load(true)
    }
    document.addEventListener('visibilitychange', visible)
    return () => {
      requestRef.current?.abort()
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', visible)
    }
  }, [])
  const maxTrend = Math.max(1, ...trend.map((item) => item.success + item.failed))
  return (
    <>
      <PageHeading
        title="运维总览"
        description="实时掌握设备备份运行状态，及时发现并处理异常。"
        action={
          <button className="button button-outline" onClick={() => onNavigate('/audit-logs')}>
            <FileText size={15} />
            查看审计
          </button>
        }
      />
      {error ? (
        <ErrorState message={error} onRetry={() => void load()} />
      ) : loading ? (
        <LoadingState label="正在加载运维数据" />
      ) : (
        <>
          <div className="stats-grid">
            <Stat
              label="设备总数"
              value={stats.devices}
              note="已纳管网络设备"
              icon={<Server />}
              onClick={() => onNavigate('/devices')}
            />
            <Stat
              label="备份成功率"
              value={stats.successRate === null ? '—' : `${stats.successRate}%`}
              note={stats.successRate === null ? '近 30 天无完成记录' : '近 30 天已完成任务'}
              icon={<CheckCircle2 />}
              green
            />
            <Stat
              label="失败设备数"
              value={stats.failed}
              note="需要尽快处理"
              icon={<AlertTriangle />}
              red
              onClick={() => onNavigate('/failed')}
            />
            <Stat
              label="未读告警"
              value={stats.alerts}
              note="待确认告警信息"
              icon={<Bell />}
              amber
              onClick={() => onNavigate('/alerts')}
            />
          </div>
          <div className="dashboard-grid">
            <section className="card chart-card">
              <div className="section-heading">
                <div>
                  <h2>备份趋势</h2>
                  <p className="muted">最近 7 天，按完成时间统计 · {zone}</p>
                </div>
                <button className="link-button" onClick={() => onNavigate('/devices')}>
                  查看设备
                </button>
              </div>
              <div className="trend-chart" aria-label="最近 7 天备份趋势">
                {trend.map((item) => (
                  <div className="trend-column" key={item.label}>
                    <div className="trend-bar" title={`成功 ${item.success}，失败 ${item.failed}`}>
                      <span
                        className="trend-success"
                        style={{ height: `${(item.success / maxTrend) * 100}%` }}
                      />
                      <span
                        className="trend-failed"
                        style={{ height: `${(item.failed / maxTrend) * 100}%` }}
                      />
                    </div>
                    <small>{item.label}</small>
                  </div>
                ))}
              </div>
              <div className="trend-legend">
                <span>
                  <i className="legend-success" />
                  成功
                </span>
                <span>
                  <i className="legend-failed" />
                  失败
                </span>
              </div>
            </section>
            <section className="card quick-card">
              <h2>快速操作</h2>
              <div className="quick-actions">
                <button onClick={() => onNavigate('/devices')}>
                  <Server size={17} />
                  管理设备
                </button>
                <button onClick={() => onNavigate('/alerts')}>
                  <Bell size={17} />
                  查看告警
                </button>
                <button onClick={() => onNavigate('/settings')}>
                  <Settings size={17} />
                  系统设置
                </button>
              </div>
            </section>
          </div>
        </>
      )}
    </>
  )
}
function Stat({
  label,
  value,
  note,
  icon,
  green,
  red,
  amber,
  onClick,
}: {
  label: string
  value: React.ReactNode
  note: string
  icon: React.ReactNode
  green?: boolean
  red?: boolean
  amber?: boolean
  onClick?: () => void
}) {
  const content = (
    <>
      <div>
        <span>{label}</span>
        <strong>{value}</strong>
        <small>{note}</small>
      </div>
      <span className={`stat-icon ${green ? 'green' : red ? 'red' : amber ? 'amber' : ''}`}>
        {icon}
      </span>
    </>
  )
  return onClick ? (
    <button className="card stat stat-button" onClick={onClick}>
      {content}
    </button>
  ) : (
    <section className="card stat">{content}</section>
  )
}

function Alerts() {
  const [deleting, setDeleting] = useState<Alert | null>(null)
  const [pending, setPending] = useState(false)
  const [items, setItems] = useState<Alert[]>([])
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const { notify } = useFeedback()
  const pageSize = 10
  async function load() {
    setLoading(true)
    try {
      const data = await alertApi.listAlerts({ page, page_size: pageSize })
      if (!data.items.length && page > 1) {
        setPage(Math.max(1, Math.ceil(data.total / pageSize)))
        return
      }
      setItems(data.items)
      setTotal(data.total)
      setError('')
    } catch (err) {
      setError(err instanceof Error ? err.message : '告警加载失败')
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    void load()
  }, [page])
  async function mutate(action: () => Promise<unknown>, message: string) {
    setPending(true)
    try {
      await action()
      notify(message)
      void load()
    } catch (err) {
      notify(err instanceof Error ? err.message : '操作失败', 'error')
    } finally {
      setPending(false)
      setDeleting(null)
    }
  }
  return (
    <>
      <PageHeading
        title="告警管理"
        description="查看并处理系统告警"
        action={
          <button
            className="button button-outline"
            disabled={pending || total === 0}
            onClick={() => void mutate(alertApi.markAllAlertsRead, '所有告警已标记为已读')}
          >
            全部已读
          </button>
        }
      />
      {error ? (
        <ErrorState message={error} onRetry={() => void load()} />
      ) : (
        <section className="card">
          {loading ? (
            <LoadingState label="正在加载告警" />
          ) : (
            <>
              <div className="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>告警内容</th>
                      <th>设备</th>
                      <th>级别</th>
                      <th>状态</th>
                      <th>时间</th>
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {items.map((item) => (
                      <tr key={item.id}>
                        <td>
                          <strong>{item.title}</strong>
                          <div className="table-subtext">{formatBackupMessage(item.message)}</div>
                        </td>
                        <td>{item.device_name || '-'}</td>
                        <td>
                          <span
                            className={`badge ${item.severity === 'error' ? 'danger-badge' : item.severity === 'warning' ? 'warning-badge' : 'muted-badge'}`}
                          >
                            {{ error: '错误', warning: '警告', info: '提示' }[item.severity] ||
                              item.severity}
                          </span>
                        </td>
                        <td>
                          {item.is_read ? '已读' : <strong className="unread-text">未读</strong>}
                        </td>
                        <td>{formatDate(item.created_at)}</td>
                        <td>
                          <div className="row-actions">
                            {!item.is_read && (
                              <button
                                className="link-button"
                                disabled={pending}
                                onClick={() =>
                                  void mutate(
                                    () => alertApi.markAlertRead(item.id),
                                    '告警已标记为已读',
                                  )
                                }
                              >
                                标记已读
                              </button>
                            )}
                            <button
                              className="link-button danger"
                              disabled={pending}
                              onClick={() => setDeleting(item)}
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
                  <div className="empty">
                    <Bell size={34} />
                    <strong>暂无告警</strong>
                    <span>当前没有需要处理的告警</span>
                  </div>
                )}
              </div>
              <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />
            </>
          )}
        </section>
      )}
      {deleting && (
        <ConfirmDialog
          title="删除告警"
          description={'确认删除“' + deleting.title + '”？'}
          confirmLabel="删除"
          pending={pending}
          onClose={() => setDeleting(null)}
          onConfirm={() => void mutate(() => alertApi.deleteAlert(deleting.id), '告警已删除')}
        />
      )}
    </>
  )
}

function Baselines() {
  const [error, setError] = useState('')
  const [items, setItems] = useState<Baseline[]>([])
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState<Baseline | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Baseline | null>(null)
  const [pending, setPending] = useState(false)
  const { notify } = useFeedback()
  const pageSize = 10
  async function load() {
    setLoading(true)
    try {
      const data = await baselineApi.listBaselines({ page, page_size: pageSize })
      setError('')
      if (!data.items.length && page > 1) {
        setPage(Math.max(1, Math.ceil(data.total / pageSize)))
        return
      }
      setItems(data.items)
      setTotal(data.total)
    } catch (err) {
      setError(err instanceof Error ? err.message : '基线加载失败')
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    void load()
  }, [page])
  async function remove() {
    if (!deleting) return
    setPending(true)
    try {
      await baselineApi.deleteBaseline(deleting.id)
      notify('基线已删除')
      setDeleting(null)
      await load()
    } catch (err) {
      setDeleting(null)
      notify(err instanceof Error ? err.message : '删除失败', 'error')
    } finally {
      setPending(false)
    }
  }
  return (
    <>
      <PageHeading
        title="基线管理"
        description="维护配置基线和偏差检查"
        action={
          <button className="button button-primary" onClick={() => setEditing('new')}>
            <ShieldCheck size={15} />
            新增基线
          </button>
        }
      />
      <section className="card">
        {error ? (
          <ErrorState message={error} onRetry={() => void load()} />
        ) : loading ? (
          <LoadingState label="正在加载基线" />
        ) : (
          <>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>作用域</th>
                    <th>目标</th>
                    <th>配置内容</th>
                    <th>更新时间</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((item) => (
                    <tr key={item.id}>
                      <td>{item.scope === 'device' ? '设备' : '分组'}</td>
                      <td>{item.device?.name || item.group?.name || '-'}</td>
                      <td>
                        <code className="content-preview">{item.content.slice(0, 80)}</code>
                      </td>
                      <td>{formatDate(item.updated_at)}</td>
                      <td>
                        <div className="row-actions">
                          <button className="link-button" onClick={() => setEditing(item)}>
                            编辑
                          </button>
                          <button className="link-button danger" onClick={() => setDeleting(item)}>
                            删除
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!items.length && (
                <div className="empty">
                  <ShieldCheck size={34} />
                  <strong>暂无基线</strong>
                  <span>新增配置基线开始进行偏差检查</span>
                </div>
              )}
            </div>
            <Pagination page={page} pageSize={pageSize} total={total} onChange={setPage} />
          </>
        )}
      </section>
      {editing && (
        <BaselineDialog
          baseline={editing === 'new' ? undefined : editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            const isNew = editing === 'new'
            setEditing(null)
            notify(isNew ? '基线已创建' : '基线已更新')
            void load()
          }}
        />
      )}
      {deleting && (
        <ConfirmDialog
          title="删除基线"
          description="确定删除这条配置基线吗？"
          confirmLabel="删除"
          pending={pending}
          onConfirm={() => void remove()}
          onClose={() => setDeleting(null)}
        />
      )}
    </>
  )
}
function BaselineDialog({
  baseline,
  onClose,
  onSaved,
}: {
  baseline?: Baseline
  onClose: () => void
  onSaved: () => void
}) {
  const [content, setContent] = useState(baseline?.content || '')
  const [scope, setScope] = useState<Baseline['scope']>(baseline?.scope || 'device')
  const [targetId, setTargetId] = useState(String(baseline?.device_id || baseline?.group_id || ''))
  const [devices, setDevices] = useState<Device[]>([])
  const [groups, setGroups] = useState<{ id: number; name: string }[]>([])
  const [ready, setReady] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (baseline) return
    const controller = new AbortController()
    Promise.all([deviceApi.listTargets(controller.signal), deviceApi.listGroups(controller.signal)])
      .then(([deviceData, groupData]) => {
        if (controller.signal.aborted) return
        setReady(true)
        setDevices(deviceData.items)
        setGroups(groupData.items)
      })
      .catch(() => {
        if (!controller.signal.aborted) setError('目标列表加载失败')
      })
    return () => controller.abort()
  }, [baseline])
  async function submit(event: React.FormEvent) {
    event.preventDefault()
    if (!content.trim()) {
      setError('请填写配置内容')
      return
    }
    if (!baseline && !targetId) {
      setError(scope === 'device' ? '请选择设备' : '请选择分组')
      return
    }
    setPending(true)
    setError('')
    try {
      const id = Number(targetId)
      const target = scope === 'device' ? { device_id: id } : { group_id: id }
      if (baseline) await baselineApi.updateBaseline(baseline.id, { scope, content })
      else await baselineApi.createBaseline({ scope, content, ...target })
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败')
    } finally {
      setPending(false)
    }
  }
  return (
    <Modal label={baseline ? '编辑基线' : '新增基线'} onClose={onClose} pending={pending}>
      <div className="dialog-head">
        <h2>{baseline ? '编辑基线' : '新增基线'}</h2>
        <button className="icon-button" onClick={onClose} disabled={pending} aria-label="关闭">
          <X size={17} />
        </button>
      </div>
      <form className="stack" onSubmit={submit}>
        <label>
          作用域
          <select
            value={scope}
            onChange={(event) => {
              setScope(event.target.value as Baseline['scope'])
              setTargetId('')
            }}
            disabled={Boolean(baseline)}
          >
            <option value="device">设备</option>
            <option value="group">分组</option>
          </select>
        </label>
        {!baseline && (
          <label>
            {scope === 'device' ? '目标设备' : '目标分组'}
            <select value={targetId} onChange={(event) => setTargetId(event.target.value)} required>
              <option value="">请选择</option>
              {(scope === 'device' ? devices : groups).map((item) => (
                <option value={item.id} key={item.id}>
                  {item.name}
                </option>
              ))}
            </select>
            {ready && !(scope === 'device' ? devices : groups).length && (
              <small className="muted">
                {scope === 'device' ? '请先在设备管理中添加设备' : '请先在设备管理中创建分组'}
              </small>
            )}
          </label>
        )}
        <label>
          配置内容
          <textarea
            value={content}
            onChange={(event) => setContent(event.target.value)}
            rows={14}
            required
            placeholder="粘贴标准配置内容"
          />
        </label>
        {error && (
          <div className="alert-error" role="alert">
            {error}
          </div>
        )}
        <div className="dialog-actions">
          <button
            type="button"
            className="button button-outline"
            disabled={pending}
            onClick={onClose}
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

function AuditLogs() {
  const [items, setItems] = useState<AuditLog[]>([])
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  async function load() {
    setLoading(true)
    try {
      const data = await auditApi.listAuditLogs({ page, page_size: 15 })
      setItems(data.items)
      setTotal(data.total)
      setError('')
    } catch (err) {
      setError(err instanceof Error ? err.message : '审计日志加载失败')
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => {
    void load()
  }, [page])
  return (
    <>
      <PageHeading title="审计日志" description="追踪管理员操作记录" />
      <section className="card">
        {error ? (
          <ErrorState message={error} onRetry={() => void load()} />
        ) : loading ? (
          <LoadingState label="正在加载审计日志" />
        ) : (
          <>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>时间</th>
                    <th>操作者</th>
                    <th>动作</th>
                    <th>资源</th>
                    <th>详情</th>
                    <th>客户端 IP</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((item) => (
                    <tr key={item.id}>
                      <td>{formatDate(item.created_at)}</td>
                      <td>{item.username || '-'}</td>
                      <td>{item.action}</td>
                      <td>
                        {item.target_type} #{item.target_id}
                      </td>
                      <td>{item.detail || '-'}</td>
                      <td>{item.client_ip || '-'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!items.length && (
                <div className="empty">
                  <FileText size={34} />
                  <strong>暂无审计记录</strong>
                  <span>系统操作记录会显示在这里</span>
                </div>
              )}
            </div>
            <Pagination page={page} pageSize={15} total={total} onChange={setPage} />
          </>
        )}
      </section>
    </>
  )
}

function FailedDevices({ onNavigate }: { onNavigate: (path: string) => void }) {
  const [retrying, setRetrying] = useState<number | null>(null)
  const [items, setItems] = useState<Device[]>([])
  const [page, setPage] = useState(1)
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const { notify } = useFeedback()
  const requestRef = useRef<AbortController | null>(null)
  const { waiting, track } = useBackupRefresh(items, () => load(true))
  async function load(silent = false) {
    if (silent && requestRef.current) return
    requestRef.current?.abort()
    const c = new AbortController()
    requestRef.current = c
    if (!silent) setLoading(true)
    try {
      const data = await failedApi.listFailedDevices({ page, page_size: 10 }, c.signal)
      if (c.signal.aborted) return
      if (!data.items.length && page > 1) {
        setPage(Math.max(1, Math.ceil(data.total / 10)))
        return
      }
      setItems(data.items)
      setTotal(data.total)
      setError('')
    } catch (err) {
      if (!c.signal.aborted) setError(err instanceof Error ? err.message : '失败设备加载失败')
    } finally {
      if (requestRef.current === c) requestRef.current = null
      if (!c.signal.aborted) setLoading(false)
    }
  }
  useEffect(() => {
    void load()
    return () => requestRef.current?.abort()
  }, [page])
  return (
    <>
      <PageHeading
        title="失败设备"
        description="处理最近备份失败的设备"
        action={
          <button className="button button-outline" onClick={() => void load()}>
            刷新
          </button>
        }
      />
      {error ? (
        <ErrorState message={error} onRetry={() => void load()} />
      ) : (
        <section className="card">
          {loading ? (
            <LoadingState label="正在加载失败设备" />
          ) : (
            <>
              <div className="table-wrap">
                <table className="failed-table">
                  <thead>
                    <tr>
                      <th>设备</th>
                      <th>IP 地址</th>
                      <th>失败原因</th>
                      <th>失败时间</th>
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {items.map((item) => (
                      <tr key={item.id}>
                        <td>
                          <button
                            className="link-button device-name-link"
                            onClick={() => onNavigate('/devices/' + item.id)}
                          >
                            <strong>{item.name}</strong>
                          </button>
                        </td>
                        <td>{item.ip}</td>
                        <td className="failure-reason">
                          {formatBackupMessage(item.last_failure_reason || '备份失败')}
                        </td>
                        <td>{formatDate(item.last_backup_at)}</td>
                        <td>
                          {item.collection_mode === 'sftp_push' ? (
                            <button
                              className="link-button"
                              onClick={() => onNavigate('/devices/' + item.id)}
                            >
                              查看上传
                            </button>
                          ) : (
                            <button
                              className="link-button"
                              disabled={
                                retrying !== null ||
                                waiting.has(item.id) ||
                                !item.enabled ||
                                item.last_backup_status === 'retrying'
                              }
                              onClick={async () => {
                                setRetrying(item.id)
                                try {
                                  await deviceApi.triggerBackup(item.id)
                                  track(item)
                                  notify('重试任务已触发')
                                } catch (err) {
                                  notify(err instanceof Error ? err.message : '重试失败', 'error')
                                } finally {
                                  setRetrying(null)
                                }
                              }}
                            >
                              {!item.enabled
                                ? '已禁用'
                                : item.last_backup_status === 'retrying'
                                  ? '等待重试'
                                  : retrying === item.id
                                    ? '提交中…'
                                    : waiting.has(item.id)
                                      ? '已提交'
                                      : '重试备份'}
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {!items.length && (
                  <div className="empty">
                    <CheckCircle2 size={34} />
                    <strong>暂无失败设备</strong>
                    <span>当前设备备份运行正常</span>
                  </div>
                )}
              </div>
              <Pagination page={page} pageSize={10} total={total} onChange={setPage} />
            </>
          )}
        </section>
      )}
    </>
  )
}

function NotFound({ onNavigate }: { onNavigate: (path: string) => void }) {
  return (
    <section className="not-found">
      <strong>404</strong>
      <h1>页面不存在</h1>
      <p>你访问的页面可能已被移除或地址不正确。</p>
      <button className="button button-primary" onClick={() => onNavigate('/dashboard')}>
        返回仪表盘
      </button>
    </section>
  )
}

function App() {
  const [path, setPath] = useState(window.location.pathname)
  const [authenticated, setAuthenticated] = useState(() => Boolean(getToken()) && !isTokenExpired())
  const { notify } = useFeedback()
  const navigate = (next: string, replace = false) => {
    if (window.location.pathname !== next) {
      if (replace) history.replaceState({}, '', next)
      else history.pushState({}, '', next)
    }
    setPath(next)
    window.scrollTo(0, 0)
  }
  useEffect(() => {
    let timer: number
    const check = () => {
      clearTimeout(timer)
      const valid = Boolean(getToken()) && !isTokenExpired()
      if (!valid) {
        if (getToken()) removeToken()
        setAuthenticated(false)
        navigate('/login', true)
        return
      }
      setAuthenticated(true)
      const current = window.location.pathname
      if (current === '/' || current === '/login') navigate('/dashboard', true)
      else setPath(current)
      const left = Date.parse(getTokenExpiry()!) - Date.now()
      timer = window.setTimeout(check, Math.max(1, Math.min(left, 60000)))
    }
    check()
    const events = ['popstate', 'storage', 'pageshow', 'focus', 'nch-session-changed']
    events.forEach((type) => window.addEventListener(type, check))
    document.addEventListener('visibilitychange', check)
    return () => {
      clearTimeout(timer)
      events.forEach((type) => window.removeEventListener(type, check))
      document.removeEventListener('visibilitychange', check)
    }
  }, [authenticated])
  useEffect(() => {
    const title = path.startsWith('/devices/') ? '设备详情' : routeForPath(path)?.label
    document.title = (authenticated ? title || '页面不存在' : '登录') + ' · NetConfigHub'
  }, [path, authenticated])
  const logout = () => {
    const token = getToken()
    if (token)
      void apiClient
        .post('/auth/logout', undefined, { headers: { Authorization: 'Bearer ' + token } })
        .catch(() => notify('本地已退出，服务端会话注销未确认', 'error'))
    removeToken()
    setAuthenticated(false)
    navigate('/login', true)
    notify('已退出登录', 'info')
  }
  if (!authenticated)
    return (
      <Login
        onLogin={() => {
          setAuthenticated(true)
          navigate('/dashboard', true)
        }}
      />
    )
  return (
    <Shell
      path={path === '/' || path === '/login' ? '/dashboard' : path}
      onNavigate={navigate}
      onLogout={logout}
    />
  )
}

createRoot(document.getElementById('app')!).render(
  <React.StrictMode>
    <FeedbackProvider>
      <App />
    </FeedbackProvider>
  </React.StrictMode>,
)
