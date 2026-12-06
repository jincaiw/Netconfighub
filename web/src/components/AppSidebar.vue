<template>
  <t-menu
    :value="activeKey"
    :collapsed="collapsed"
    :theme="settingStore.displayMode"
    class="app-menu"
    @change="handleMenuSelect"
  >
    <t-menu-group title="总览">
      <t-menu-item value="Dashboard">
        <template #icon><DashboardIcon /></template>
        仪表盘
      </t-menu-item>
    </t-menu-group>
    <t-menu-group title="运维监控">
      <t-menu-item v-for="item in opsItems" :key="item.key" :value="item.key">
        <template #icon><component :is="item.icon" /></template>
        {{ item.label }}
      </t-menu-item>
    </t-menu-group>
    <t-menu-group title="系统">
      <t-menu-item value="Settings">
        <template #icon><SettingIcon /></template>
        系统设置
      </t-menu-item>
    </t-menu-group>
  </t-menu>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useSettingStore } from '@/stores/setting'
import {
  DashboardIcon,
  ServerIcon,
  ErrorTriangleIcon,
  NotificationIcon,
  SecuredIcon,
  FileIcon,
  SettingIcon,
} from 'tdesign-icons-vue-next'

defineProps<{ collapsed: boolean }>()
const emit = defineEmits<{ navigate: [] }>()

const router = useRouter()
const route = useRoute()
const settingStore = useSettingStore()

const activeKey = computed(() => {
  const name = route.name as string
  if (name === 'DeviceDetail') return 'DeviceList'
  return name
})

const opsItems: Array<{ label: string; key: string; icon: Component }> = [
  { label: '设备管理', key: 'DeviceList', icon: ServerIcon },
  { label: '失败设备', key: 'FailedDevices', icon: ErrorTriangleIcon },
  { label: '告警管理', key: 'AlertList', icon: NotificationIcon },
  { label: '基线管理', key: 'BaselineManage', icon: SecuredIcon },
  { label: '审计日志', key: 'AuditLogs', icon: FileIcon },
]

function handleMenuSelect(key: string | number) {
  router.push({ name: String(key) })
  emit('navigate')
}
</script>

<style scoped>
.app-menu {
  /* TDesign 默认菜单宽 232px，高于选择器的规则会盖过 width:100%，导致菜单比侧栏宽 12px、
     用相同底色盖住侧栏右边框并侵入内容区（顶栏以下竖线"消失"）。必须强制为侧栏宽度。 */
  width: 100% !important;
  max-width: 100%;
  box-sizing: border-box;
  /* 占据 logo 行与用户卡之间的剩余空间，内容超出时自身滚动 */
  flex: 1 1 0;
  min-height: 0;
  overflow-y: auto;
  padding: 14px 10px;
}

:deep(.t-menu__item) {
  margin-bottom: 4px;
  border-radius: var(--td-radius-default);
}

:deep(.t-menu__item:hover) {
  background-color: var(--td-bg-color-container-hover);
}

:deep(.t-menu__item.t-is-active) {
  font-weight: 600;
  color: var(--shadcn-foreground) !important;
  background-color: var(--shadcn-muted) !important;
}

:deep(.t-menu-group__title) {
  color: var(--shadcn-muted-foreground);
  font-size: 12px;
  font-weight: 500;
  padding: 12px 8px 4px;
}
</style>
