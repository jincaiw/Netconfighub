<template>
  <div class="device-table-wrap" aria-label="设备列表">
    <!-- 窄屏：卡片列表。表格的固定首列/操作列会把中间列挤出屏幕，卡片更适合小屏阅读与操作。 -->
    <t-loading v-if="isMobile" :loading="loading" size="small">
      <div class="device-cards">
        <article v-for="row in devices" :key="row.id" class="device-card">
          <div class="device-card__head">
            <span class="device-card__name">{{ row.name }}</span>
            <BackupStatus :status="row.last_backup_status" />
          </div>
          <dl class="device-card__meta">
            <div>
              <dt>IP 地址</dt>
              <dd>{{ row.ip }}</dd>
            </div>
            <div>
              <dt>厂商 / 型号</dt>
              <dd>{{ vendorLabelMap[row.vendor] || row.vendor }} · {{ modelLabelMap[row.model] || row.model }}</dd>
            </div>
            <div>
              <dt>采集方式</dt>
              <dd>{{ row.collection_mode === 'sftp_push' ? 'SFTP 主动上传' : '平台拉取' }}</dd>
            </div>
            <div>
              <dt>最近备份</dt>
              <dd><span class="datetime-cell">{{ formatDateTime(row.last_backup_at) }}</span></dd>
            </div>
          </dl>
          <div class="device-card__foot">
            <span class="device-card__switch">
              <t-switch
                :model-value="row.enabled"
                :aria-label="`${row.enabled ? '禁用' : '启用'}设备 ${row.name}`"
                @change="() => emit('toggle', row)"
              />
              <span>{{ row.enabled ? '已启用' : '已禁用' }}</span>
            </span>
            <span class="device-card__actions">
              <t-button size="small" variant="text" theme="primary" @click="emit('detail', row.id)">详情</t-button>
              <t-button size="small" variant="text" @click="emit('edit', row)">编辑</t-button>
              <t-button
                size="small"
                variant="text"
                :disabled="row.collection_mode === 'sftp_push'"
                :title="row.collection_mode === 'sftp_push' ? '该设备使用 SFTP 主动上传，平台不会拉取' : ''"
                @click="emit('backup', row.id)"
              >
                备份
              </t-button>
              <t-button size="small" variant="text" theme="danger" @click="emit('delete', row)">删除</t-button>
            </span>
          </div>
        </article>
        <AppEmpty v-if="!devices.length && !loading" title="暂无设备" description="点击右上角「添加设备」纳管第一台网络设备" />
      </div>
    </t-loading>

    <t-table
      v-else
      :data="devices"
      :columns="columns"
      :loading="loading"
      :pagination="pagination"
      row-key="id"
      size="small"
      table-layout="fixed"
      @page-change="(p: any) => emit('page-change', p)"
    >
      <template #name="{ row }">{{ row.name }}</template>
      <template #vendor="{ row }">{{ vendorLabelMap[row.vendor] || row.vendor }}</template>
      <template #model="{ row }">{{ modelLabelMap[row.model] || row.model }}</template>
      <template #group_name="{ row }">{{ row.group_name || '-' }}</template>
      <template #collection_mode="{ row }">
        <t-tag v-if="row.collection_mode === 'sftp_push'" theme="primary" variant="light" size="small">
          SFTP 主动上传
        </t-tag>
        <t-tag v-else variant="outline" size="small">平台拉取</t-tag>
      </template>
      <template #enabled="{ row }">
        <t-switch
          :model-value="row.enabled"
          :aria-label="`${row.enabled ? '禁用' : '启用'}设备 ${row.name}`"
          @change="() => emit('toggle', row)"
        />
      </template>
      <template #last_backup_status="{ row }">
        <BackupStatus :status="row.last_backup_status" />
      </template>
      <template #last_backup_at="{ row }">
        <span class="datetime-cell" :title="row.last_backup_at || ''">{{ formatDateTime(row.last_backup_at) }}</span>
      </template>
      <template #actions="{ row }">
        <t-space size="small" class="device-actions">
          <t-button size="small" variant="text" theme="primary" @click="emit('detail', row.id)">详情</t-button>
          <t-button size="small" variant="text" @click="emit('edit', row)">编辑</t-button>
          <t-button
            size="small"
            variant="text"
            :disabled="row.collection_mode === 'sftp_push'"
            :title="row.collection_mode === 'sftp_push' ? '该设备使用 SFTP 主动上传，平台不会拉取' : ''"
            @click="emit('backup', row.id)"
          >
            备份
          </t-button>
          <t-button size="small" variant="text" theme="danger" @click="emit('delete', row)">删除</t-button>
        </t-space>
      </template>
      <template #empty><AppEmpty title="暂无设备" description="点击右上角「添加设备」纳管第一台网络设备" /></template>
    </t-table>

    <t-pagination
      v-if="isMobile && pagination && pagination.total > pagination.pageSize"
      class="device-cards__pagination"
      :current="pagination.current"
      :page-size="pagination.pageSize"
      :total="pagination.total"
      :show-page-size="false"
      @change="(p: any) => emit('page-change', { current: p.current, pageSize: p.pageSize })"
    />
  </div>
</template>

<script setup lang="ts">
import { type PrimaryTableCol } from 'tdesign-vue-next'
import BackupStatus from '@/components/BackupStatus.vue'
import AppEmpty from '@/components/AppEmpty.vue'
import { useIsMobile } from '@/composables/useIsMobile'
import { formatDateTime } from '@/utils/datetime'
import type { Device } from '@/types'

defineProps<{
  devices: Device[]
  loading: boolean
  vendorLabelMap: Record<string, string>
  modelLabelMap: Record<string, string>
  pagination?: Record<string, any>
}>()

const { isMobile } = useIsMobile()

const emit = defineEmits<{
  (e: 'toggle', device: Device): void
  (e: 'detail', id: number): void
  (e: 'edit', device: Device): void
  (e: 'backup', id: number): void
  (e: 'delete', device: Device): void
  (e: 'page-change', payload: { current: number; pageSize: number }): void
}>()

// 保留原生 table/tr 渲染（E2E 依赖 page.locator('table') / page.locator('tr')），
// 首列固定 + 横向滚动替代原 min-width:1080px，桌面结构不变，窄屏改用卡片列表。
const columns: PrimaryTableCol<Device>[] = [
  { title: '名称', colKey: 'name', width: 132, fixed: 'left', ellipsis: true },
  { title: 'IP 地址', colKey: 'ip', width: 124 },
  { title: '厂商', colKey: 'vendor', width: 64 },
  { title: '型号', colKey: 'model', width: 72 },
  { title: '分组', colKey: 'group_name', width: 72 },
  { title: '采集方式', colKey: 'collection_mode', width: 104 },
  { title: '启用状态', colKey: 'enabled', width: 76 },
  { title: '备份状态', colKey: 'last_backup_status', width: 88 },
  { title: '最近备份', colKey: 'last_backup_at', width: 168 },
  // 操作列右侧吸附：窄屏横向滚动时始终可见。
  { title: '操作', colKey: 'actions', width: 204, fixed: 'right' },
]
</script>

<style scoped>
.device-table-wrap {
  width: 100%;
  overflow-x: auto;
}

.device-actions {
  flex-wrap: nowrap;
}

:deep(.t-table__th),
:deep(.t-table__td) {
  white-space: nowrap;
}

/* 窄屏卡片列表 */
.device-cards {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.device-card {
  padding: 12px 14px;
  border: 1px solid var(--shadcn-border);
  border-radius: var(--shadcn-radius);
  background: var(--shadcn-card);
}
.device-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.device-card__name {
  font-size: 14px;
  font-weight: 600;
  color: var(--shadcn-foreground);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.device-card__meta {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px 12px;
  margin: 10px 0;
}
.device-card__meta dt {
  font-size: 12px;
  color: var(--shadcn-muted-foreground);
}
.device-card__meta dd {
  margin: 2px 0 0;
  font-size: 13px;
  color: var(--shadcn-foreground);
}
.device-card__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--shadcn-border);
}
.device-card__switch {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--shadcn-muted-foreground);
}
.device-card__actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
}
.device-cards__pagination {
  margin-top: 12px;
  justify-content: center;
}

@media (max-width: 768px) {
  .device-actions {
    flex-wrap: wrap;
  }
}
</style>
