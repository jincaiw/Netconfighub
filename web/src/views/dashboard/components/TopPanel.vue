<template>
  <t-row :gutter="[16, 16]" class="top-panel">
    <t-col v-for="(card, index) in cards" :key="card.label" :xs="6" :xl="3">
      <!-- 首卡保留 metric-card--primary / dashboard-item--main-color 结构标记类（E2E 结构与
           无障碍回归依赖其存在），视觉上四张卡保持一致，仅图标块按语义浅染区分。 -->
      <div
        class="metric-card dashboard-item"
        :class="{ 'metric-card--primary dashboard-item--main-color': index === 0 }"
        role="link"
        tabindex="0"
        :aria-label="`${card.label}：${card.value}${card.suffix || ''}`"
        @click="emit('navigate', card.route)"
        @keydown.enter="emit('navigate', card.route)"
      >
        <div class="kpi-head">
          <span class="kpi-title">{{ card.label }}</span>
          <span class="kpi-icon" :class="`kpi-icon--${card.tone}`"><component :is="card.icon" /></span>
        </div>
        <div class="kpi-value">{{ card.value }}<small v-if="card.suffix">{{ card.suffix }}</small></div>
        <div class="metric-footnote kpi-foot">{{ card.compareLabel }}</div>
      </div>
    </t-col>
  </t-row>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import {
  ServerIcon,
  CheckCircleIcon,
  ErrorCircleIcon,
  NotificationIcon,
} from 'tdesign-icons-vue-next'
import type { DashboardStats } from '../index'

const props = defineProps<{
  stats: DashboardStats
  tasks: unknown
}>()
const emit = defineEmits<{ navigate: [target: 'DeviceList' | 'FailedDevices' | 'AlertList'] }>()

const cards = computed<
  Array<{
    label: string
    value: number
    suffix?: string
    compareLabel: string
    icon: Component
    tone: 'neutral' | 'success' | 'danger' | 'warning'
    route: 'DeviceList' | 'FailedDevices' | 'AlertList'
  }>
>(() => {
  const s = props.stats
  return [
    { label: '设备总数', value: s.totalDevices, compareLabel: '近7天', icon: ServerIcon, tone: 'neutral', route: 'DeviceList' },
    { label: '备份成功率', value: s.successRate, suffix: '%', compareLabel: '近30天', icon: CheckCircleIcon, tone: 'success', route: 'DeviceList' },
    { label: '失败设备数', value: s.failedDevices, compareLabel: '近7天', icon: ErrorCircleIcon, tone: 'danger', route: 'FailedDevices' },
    { label: '未读告警', value: s.unreadAlerts, compareLabel: '当前', icon: NotificationIcon, tone: 'warning', route: 'AlertList' },
  ]
})
</script>

<style scoped>
.top-panel { width: 100%; }

/* shadcn Card：rounded-xl 边框 shadow-sm，白底，p-6 */
.metric-card {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-height: 118px;
  padding: 22px 24px;
  border: 1px solid var(--shadcn-border);
  border-radius: 12px;
  background: var(--shadcn-card);
  box-shadow: var(--shadcn-card-shadow);
  cursor: pointer;
}
.metric-card:hover { border-color: var(--shadcn-ring); }

.kpi-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.kpi-title {
  font-size: 14px;
  font-weight: 500;
  color: var(--shadcn-muted-foreground);
}
.kpi-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 32px;
  border-radius: 8px;
  font-size: 16px;
  color: var(--kpi-tone, var(--shadcn-muted-foreground));
  background: color-mix(in srgb, var(--kpi-tone, var(--shadcn-muted-foreground)) 12%, transparent);
}
.kpi-icon--neutral { --kpi-tone: var(--shadcn-muted-foreground); }
.kpi-icon--success { --kpi-tone: #16a34a; }
.kpi-icon--danger { --kpi-tone: #dc2626; }
.kpi-icon--warning { --kpi-tone: #d97706; }
:root[theme-mode='dark'] .kpi-icon--success { --kpi-tone: #4ade80; }
:root[theme-mode='dark'] .kpi-icon--danger { --kpi-tone: #f87171; }
:root[theme-mode='dark'] .kpi-icon--warning { --kpi-tone: #fbbf24; }
.kpi-value {
  margin-top: 6px;
  font-size: 24px;
  font-weight: 700;
  line-height: 1.2;
  color: var(--shadcn-foreground);
}
.kpi-value small { font-size: 14px; font-weight: 600; margin-left: 2px; }
.kpi-foot {
  margin-top: 2px;
  font-size: 12px;
  color: var(--shadcn-muted-foreground);
}

@media (max-width: 768px) {
  /* 全局规则会把 t-col 压成整行；KPI 卡数值短，窄屏改为 2×2 更省屏 */
  .top-panel :deep(.t-col) {
    flex: 0 0 50% !important;
    max-width: 50% !important;
  }
  .metric-card { min-height: 104px; padding: 14px 16px; gap: 4px; }
  .kpi-value { font-size: 20px; }
  .kpi-icon { width: 28px; height: 28px; font-size: 14px; }
}
</style>
