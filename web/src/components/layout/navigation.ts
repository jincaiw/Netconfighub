import {
  AlertTriangle,
  Bell,
  FileText,
  LayoutDashboard,
  Server,
  Settings,
  ShieldCheck,
  type LucideIcon,
} from 'lucide-react'

export type RouteConfig = {
  path: string
  label: string
  description: string
  icon: LucideIcon
}
export const routes: RouteConfig[] = [
  {
    path: '/dashboard',
    label: '仪表盘',
    description: '查看运维总览和备份趋势',
    icon: LayoutDashboard,
  },
  {
    path: '/devices',
    label: '设备管理',
    description: '查看、添加和维护网络设备',
    icon: Server,
  },
  {
    path: '/failed',
    label: '失败设备',
    description: '处理最近备份失败的设备',
    icon: AlertTriangle,
  },
  {
    path: '/alerts',
    label: '告警管理',
    description: '查看并处理系统告警',
    icon: Bell,
  },
  {
    path: '/baselines',
    label: '基线管理',
    description: '维护配置基线和偏差检查',
    icon: ShieldCheck,
  },
  {
    path: '/audit-logs',
    label: '审计日志',
    description: '追踪管理员操作记录',
    icon: FileText,
  },
  {
    path: '/settings',
    label: '系统设置',
    description: '管理账号、令牌和备份策略',
    icon: Settings,
  },
]

export function routeForPath(path: string): RouteConfig | undefined {
  return routes.find((route) => route.path === path)
}
