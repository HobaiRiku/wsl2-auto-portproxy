<script setup lang="ts">
import { computed, ref } from 'vue'
import { NAlert, NButton, NModal, NRadio, NRadioGroup, NSelect, NSpace } from 'naive-ui'
import { api, type DialogRequest } from './api'
import { validSource, withSources } from './configForm'
import { useI18n } from './i18n'

const props = defineProps<{ request: DialogRequest; cleansAll: boolean }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { t } = useI18n()

// Firewall commands are only shown. The page has no way to run them, because
// this local API has no login.
const command = computed(() => {
  const r = props.request
  if (r.kind === 'rule') return r.rule.revoke
  return (r.kind === 'allow' ? r.row.commands.allow : r.row.commands.revoke) || ''
})
const powershell = computed(() => (props.request.kind === 'allow' ? props.request.row.commands.powershell || '' : ''))
const port = computed(() => {
  const target = props.request.kind === 'rule' ? props.request.rule : props.request.row
  return `${target.protocol.toUpperCase()} ${target.port}`
})
const title = computed(() => t(`portDialog.title.${props.request.kind === 'rule' ? 'revoke' : props.request.kind}`, { port: port.value }))
const copied = ref('')
async function copy(text: string) {
  try { await navigator.clipboard.writeText(text); copied.value = text } catch { copied.value = '' }
}

const row = props.request.kind === 'rule' ? null : props.request.row
const mode = ref<'everyone' | 'limited' | 'local'>(row?.access === 'limited' || row?.access === 'local' ? row.access : 'everyone')
const sources = ref<string[]>(row ? [...row.sources] : [])
const invalid = computed(() => sources.value.filter((s) => !validSource(s)))
const ready = computed(() => mode.value !== 'limited' || (sources.value.length > 0 && !invalid.value.length))
const saving = ref(false)
const error = ref('')
async function save() {
  if (!row || !ready.value) return
  saving.value = true
  error.value = ''
  try {
    const doc = await api.config()
    if (doc.rejected) throw new Error(t('config.rejected', { error: doc.rejected.error }))
    const next = { everyone: null, local: [], limited: sources.value }[mode.value]
    await api.save(doc.revision, JSON.stringify(withSources(doc.config, row.protocol, row.port, next)))
    emit('saved')
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err)
  } finally { saving.value = false }
}
</script>

<template>
  <NModal :show="true" preset="card" :title="title" class="port-dialog" :style="{ maxWidth: '640px', width: 'calc(100vw - 32px)' }" @update:show="emit('close')">
    <template v-if="request.kind === 'sources'">
      <NRadioGroup v-model:value="mode"><NSpace vertical>
        <NRadio value="everyone">{{ t('portDialog.everyone') }}</NRadio>
        <NRadio value="limited">{{ t('portDialog.limited') }}</NRadio>
        <NRadio value="local">{{ t('portDialog.local') }}</NRadio>
      </NSpace></NRadioGroup>
      <NSelect v-if="mode === 'limited'" v-model:value="sources" class="dialog-sources" multiple filterable tag :show-arrow="false" :show="false" :placeholder="t('config.sourcesPlaceholder')" :aria-label="t('ports.sources')" />
      <p v-if="mode === 'limited'" class="muted tip">{{ t('portDialog.familyHint') }}</p>
      <p v-if="invalid.length" class="error">{{ t('portDialog.invalid', { value: invalid.join(', ') }) }}</p>
      <NAlert v-if="mode === 'everyone'" type="warning">{{ t('portDialog.everyoneWarning') }}</NAlert>
      <NAlert v-if="error" type="error" class="dialog-sources">{{ error }}</NAlert>
      <div class="actions"><NButton type="primary" :disabled="!ready" :loading="saving" @click="save">{{ t('portDialog.save') }}</NButton><NButton @click="emit('close')">{{ t('portDialog.cancel') }}</NButton></div>
    </template>
    <template v-else>
      <p>{{ t(`portDialog.impact.${request.kind === 'allow' ? 'allow' : 'revoke'}`) }}</p>
      <NAlert v-if="cleansAll" type="info" class="alert">{{ t('portDialog.cleansAll') }}</NAlert>
      <p class="muted">{{ t('portDialog.run') }}</p>
      <code class="command">{{ command }}</code>
      <NButton size="small" @click="copy(command)">{{ copied === command ? t('portDialog.copied') : t('portDialog.copy') }}</NButton>
      <template v-if="powershell">
        <p class="muted">{{ t('portDialog.powershell') }}</p>
        <code class="command">{{ powershell }}</code>
        <NButton size="small" @click="copy(powershell)">{{ copied === powershell ? t('portDialog.copied') : t('portDialog.copy') }}</NButton>
      </template>
      <p v-if="request.kind === 'allow'" class="muted tip">{{ t('portDialog.fromHint') }}</p>
    </template>
  </NModal>
</template>
