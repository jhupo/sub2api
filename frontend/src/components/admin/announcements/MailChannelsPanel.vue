<template>
  <section class="card p-5 text-sm text-gray-900 dark:text-gray-100" data-testid="mail-channels">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">{{ label('channels') }}</h2>
      <div class="flex gap-2">
        <button type="button" class="btn btn-secondary btn-sm" :aria-label="t('common.refresh')" :disabled="busy" @click="reload">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': busy }" />
        </button>
        <button type="button" class="btn btn-primary btn-sm" :disabled="busy || !!draft" @click="edit()"><Icon name="plus" size="sm" />{{ label('addChannel') }}</button>
      </div>
    </header>
    <p class="input-hint mt-2 leading-6">{{ label('channelHint') }}</p>
    <p v-if="!persistentKey && (channels.some(c => c.id !== 1) || (draft && draft.id !== 1))"
      class="mt-3 rounded-lg bg-amber-50 p-3 leading-5 text-amber-800 dark:bg-amber-950/30 dark:text-amber-200">
      {{ label('keyNotice') }}
    </p>
    <p v-if="feedback" aria-live="polite" class="my-3 rounded-lg p-3" :class="failed ? 'bg-red-50 text-red-700 dark:bg-red-950 dark:text-red-300' : 'bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200'">{{ feedback }}</p>
    <p v-if="loaded && !channels.some(c => c.enabled && c.configured)" class="mt-3 text-amber-600">{{ label('noChannel') }}</p>
    <div class="mt-4 grid gap-3">
      <article v-for="channel in channels" :key="channel.id" class="min-w-0 rounded-xl border p-4 dark:border-dark-600" :class="{ 'border-primary-400': draft?.id === channel.id }">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span class="badge" :class="available(channel) ? 'badge-success' : 'badge-gray'">{{ label(status(channel)) }}</span>
              <h3 class="break-all font-semibold">{{ channel.name }}</h3>
              <span v-if="channel.id === 1" class="text-xs text-gray-500">{{ label('systemSender') }}</span>
            </div>
            <p v-if="channel.host" class="mt-2 break-all">{{ channel.from_email }} <span class="text-gray-400">·</span> {{ channel.host }}:{{ channel.port }}</p>
            <p class="input-hint mt-1">{{ label('channelSent', { n: channel.sent }) }} · {{ channel.min_interval ? label('minGap', { n: channel.min_interval }) : label('followPace') }}</p>
          </div>
          <div class="flex flex-wrap gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !channel.configured" @click="test(channel)">{{ label('testChannel') }}</button>
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy || !!draft" @click="edit(channel)">{{ t('common.edit') }}</button>
            <button v-if="channel.id !== 1" type="button" class="btn btn-secondary btn-sm text-red-500" :disabled="busy || !!draft" @click="remove(channel)">{{ t('common.delete') }}</button>
          </div>
        </div>
        <p v-if="cooling(channel)" class="mt-2 font-medium text-amber-600">{{ label('cooldownEnd', { time: formatDateTime(channel.cooldown_until!) }) }}</p>
        <p v-if="channel.reason" class="mt-1 text-xs leading-5 text-amber-700 dark:text-amber-300">{{ diagnostic(channel) }}</p>
      </article>
    </div>
    <fieldset v-if="draft" ref="editor" :disabled="busy" class="mt-4 min-w-0 space-y-4 rounded-xl border border-primary-200 bg-primary-50/30 p-4 dark:border-primary-900 dark:bg-dark-800" @keydown.enter.prevent>
      <div class="flex flex-wrap items-center justify-between gap-3">
        <strong>{{ label(draft.id ? 'editChannel' : 'addChannel') }}</strong>
        <label class="flex items-center gap-2"><input v-model="draft.enabled" type="checkbox" />{{ label('channelEnabled') }}</label>
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <label><span class="input-label">{{ label('channelName') }}</span><input v-model.trim="draft.name" class="input" maxlength="80" :placeholder="label('channelExample')" /></label>
        <label><span class="input-label">{{ label('channelGap') }}</span><input v-model.number="draft.min_interval" type="number" min="0" max="86400" class="input" /></label>
        <template v-if="draft.id !== 1">
          <label><span class="input-label">{{ smtp('host') }}</span><input v-model.trim="draft.host" class="input" placeholder="smtp.example.com" autocomplete="off" /></label>
          <label><span class="input-label">{{ smtp('port') }}</span><input v-model.number="draft.port" class="input" type="number" min="1" max="65535" /></label>
          <label><span class="input-label">{{ smtp('username') }}</span><input v-model.trim="draft.username" class="input" autocomplete="off" /></label>
          <label><span class="input-label">{{ smtp('password') }}</span><input v-model="password" class="input" type="password" autocomplete="new-password" :placeholder="label(needsPassword ? 'enterPassword' : 'keepPassword')" /></label>
          <label><span class="input-label">{{ smtp('fromEmail') }}</span><input v-model.trim="draft.from_email" type="email" class="input" /></label>
          <label><span class="input-label">{{ smtp('fromName') }}</span><input v-model.trim="draft.from_name" class="input" /></label>
          <label class="flex items-center gap-2"><input v-model="draft.use_tls" type="checkbox" />{{ smtp('useTls') }}</label>
        </template>
      </div>
      <p class="input-hint">{{ label(draft.id === 1 ? 'systemHint' : 'passwordHint') }}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <button class="btn btn-secondary" type="button" @click="cancel">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" type="button" :disabled="!valid" @click="save">{{ label('saveChannel') }}</button>
      </div>
    </fieldset>
  </section>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { mailChannels, type MailChannel, type ChannelConfig, type SMTPDiagnostic } from '@/api/admin/mailChannels'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/utils/format'

defineProps<{ persistentKey: boolean }>()
const { t } = useI18n()
const label = (key: string, args = {}) => t('announcementMail.' + key, args)
const smtp = (key: string) => t('admin.settings.smtp.' + key)
const channels = ref<MailChannel[]>([])
const busy = ref(false)
const loaded = ref(false)
const draft = ref<ChannelConfig>()
const password = ref('')
const editor = ref<HTMLFieldSetElement>()
const feedback = ref('')
const failed = ref(false)
const cooling = (c: MailChannel) => !!c.cooldown_until && Date.parse(c.cooldown_until) > Date.now()
const available = (c: MailChannel) => c.enabled && c.configured && !cooling(c)
const status = (c: MailChannel) => !c.enabled ? 'disabledChannel' : !c.configured ? 'missingChannel' : cooling(c) ? 'cooling' : 'readyChannel'
const diagnostic = (d: SMTPDiagnostic) => [d.stage && label('stage_' + d.stage), d.code && 'SMTP ' + d.code, d.reason && label(d.reason)].filter(Boolean).join(' · ')
const needsPassword = computed(() => {
  const d = draft.value
  if (!d || d.id === 1) return false
  const saved = channels.value.find(channel => channel.id === d.id)
  return !saved?.configured || saved.host !== d.host || saved.port !== d.port || saved.username !== d.username || saved.use_tls !== d.use_tls
})
const valid = computed(() => {
  const c = draft.value
  return !!c && !!c.name && Number.isInteger(c.min_interval) && c.min_interval >= 0 && c.min_interval <= 86400 &&
    (c.id === 1 || (!!c.host && !!c.username && Number.isInteger(c.port) && c.port >= 1 && c.port <= 65535 &&
      /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(c.from_email) && (!needsPassword.value || !!password.value)))
})
function edit(c?: MailChannel) {
  password.value = ''
  feedback.value = ''
  draft.value = {
    id: c?.id ?? 0, revision: c?.revision ?? 0, name: c?.name ?? '', enabled: c?.enabled ?? true,
    host: c?.host ?? '', port: c?.port ?? 465, username: c?.username ?? '', from_email: c?.from_email ?? '',
    from_name: c?.from_name ?? '', min_interval: c?.min_interval ?? 0, use_tls: c?.use_tls ?? true
  }
  void nextTick(() => editor.value?.scrollIntoView?.({ block: 'nearest' }))
}
function cancel() {
  draft.value = undefined
  password.value = ''
}
async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  failed.value = false
  feedback.value = ''
  try {
    await action()
    channels.value = await mailChannels.list()
    loaded.value = true
  } catch (err) {
    failed.value = true
    const reason = (err as { reason?: string }).reason
    feedback.value = label(reason?.startsWith('MAIL_CHANNEL') ? reason : 'error')
  } finally { busy.value = false }
}
const reload = () => run(async () => {})
function save() {
  const config = draft.value
  if (!config || !valid.value) return
  void run(async () => {
    await mailChannels.save(config, password.value)
    cancel()
    feedback.value = label('channelSaved')
  })
}
function remove(c: MailChannel) {
  if (window.confirm(label('confirmRemove', { name: c.name }))) void run(async () => { await mailChannels.remove(c) })
}
function test(c: MailChannel) {
  void run(async () => {
    const result = await mailChannels.test(c.id)
    failed.value = !!result.reason
    feedback.value = c.name + ' · ' + (result.reason ? diagnostic(result) : label('testPassed'))
  })
}
defineExpose({ reload })
onMounted(reload)
</script>
