<script setup lang="ts">
import { computed, ref } from 'vue'
import { NAlert, NButton, NModal } from 'naive-ui'
import { useI18n } from './i18n'

// Commands are only shown: switching ends all work in WSL, and this local API
// has no login, so it must not be able to do that.
const props = defineProps<{ mode: 'mirrored' | 'nat'; commands: Record<string, string> }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const items = computed(() => ['switch', 'restore'].map((kind) => ({ kind, command: props.commands[kind === 'switch' ? props.mode : 'restore'] || '' })))
const copied = ref('')
async function copy(text: string) {
  try { await navigator.clipboard.writeText(text); copied.value = text } catch { copied.value = '' }
}
</script>

<template>
  <NModal :show="true" preset="card" :title="t('switch.title', { mode })" class="switch-dialog" :style="{ maxWidth: '640px', width: 'calc(100vw - 32px)' }" @update:show="emit('close')">
    <NAlert type="warning" class="alert">{{ t('switch.stops') }}</NAlert>
    <NAlert :type="mode === 'nat' ? 'warning' : 'info'" class="alert">{{ t(`switch.impact.${mode}`) }}</NAlert>
    <p>{{ t('switch.file') }}</p>
    <template v-for="item in items" :key="item.kind">
      <p class="muted">{{ t(`switch.${item.kind}`) }}</p>
      <code class="command">{{ item.command }}</code>
      <NButton size="small" @click="copy(item.command)">{{ copied === item.command ? t('portDialog.copied') : t('portDialog.copy') }}</NButton>
    </template>
    <p class="muted tip">{{ t('switch.noRestart') }}</p>
  </NModal>
</template>
