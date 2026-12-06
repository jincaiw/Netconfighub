<template>
  <div class="app-empty">
    <span class="app-empty__icon"><component :is="icon" /></span>
    <p class="app-empty__title">{{ title }}</p>
    <p v-if="description" class="app-empty__desc empty-state-text">{{ description }}</p>
    <slot />
  </div>
</template>

<script setup lang="ts">
import type { Component } from 'vue'
import { FileIcon } from 'tdesign-icons-vue-next'

// 统一的空状态：浅染图标块 + 主文案 + 可选说明，替代各页面零散的「暂无数据」文本。
withDefaults(
  defineProps<{
    title?: string
    description?: string
    icon?: Component
  }>(),
  {
    title: '暂无数据',
    description: '',
    icon: FileIcon,
  },
)
</script>

<style scoped>
.app-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 36px 16px;
  text-align: center;
}
.app-empty__icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  border-radius: 10px;
  background: var(--shadcn-muted);
  color: var(--shadcn-muted-foreground);
  font-size: 20px;
}
.app-empty__title {
  margin-top: 4px;
  font-size: 14px;
  font-weight: 500;
  color: var(--shadcn-foreground);
}
.app-empty__desc {
  font-size: 12px;
  line-height: 1.6;
  color: var(--td-text-color-secondary);
}
</style>
