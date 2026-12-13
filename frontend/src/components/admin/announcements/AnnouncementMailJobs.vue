<template>
  <BaseDialog show width="wide" :title="label('jobs')" @close="emit('close')">
    <div class="space-y-4 text-sm text-gray-700 dark:text-gray-200">
      <div class="flex items-center justify-between gap-2">
        <p class="input-hint">{{ label('details') }}</p>
        <button class="btn btn-secondary" :aria-label="t('common.refresh')" :disabled="loading" @click="load(page)">
          <Icon name="refresh" size="sm" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
      <div v-if="!jobs.length" class="py-12 text-center text-gray-500">{{ loading ? t('common.loading') : label('none') }}</div>
      <article v-for="job in jobs" :key="job.id" class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-600">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="min-w-0 flex-1">
            <h4 class="break-words font-semibold">#{{ job.id }} · {{ job.subject }}</h4>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ formatDateTime(job.scheduled_at) }} · {{ label(job.audience) }}
              <template v-if="job.announcement_id"> · #{{ job.announcement_id }}</template>
              <template v-if="job.unread_only"> · {{ label('unread') }}</template>
              · {{ label('speed', { n: job.per_minute }) }}
            </p>
          </div>
          <span class="badge" :class="badge(job)">{{ label(job.status) }}</span>
        </div>
        <div class="flex items-center gap-3">
          <div class="h-2 flex-1 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
            <div class="h-full rounded-full bg-primary-500 transition-all" :style="{ width: done(job) / job.total * 100 + '%' }" />
          </div>
          <span class="text-xs tabular-nums">{{ done(job) }} / {{ job.total }}</span>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap gap-3 text-xs">
            <span class="text-emerald-600 dark:text-emerald-400">{{ label('sent') }} {{ job.sent }}</span>
            <span :class="{ 'text-red-500': job.failed }">{{ label('failed') }} {{ job.failed }}</span>
            <span>{{ label('skipped') }} {{ job.skipped }}</span>
            <span v-if="job.uncertain" class="text-amber-600 dark:text-amber-400">{{ label('uncertain') }} {{ job.uncertain }}</span>
          </div>
          <div class="flex flex-wrap gap-2">
            <button v-for="action in actions(job)" :key="action" class="btn btn-secondary px-3 py-1 text-xs"
              :class="{ 'text-red-500': action === 'cancel' }" :disabled="busy" @click="control(job, action)">{{ label(action) }}</button>
          </div>
        </div>
        <p v-if="job.uncertain" class="input-hint">{{ label('unconfirmed') }}</p>
        <p v-if="job.last_error && job.last_error !== 'unconfirmed' && (job.failed || job.status === 'running' || job.last_error === 'inactive')" class="input-hint">{{ label(job.last_error) }}</p>
      </article>
    </div>
    <template #footer>
      <template v-if="pages > 1">
        <button class="btn btn-secondary" :disabled="page <= 1 || loading" @click="load(page - 1)">{{ label('back') }}</button>
        <span class="text-sm text-gray-500">{{ page }} / {{ pages }}</span>
        <button class="btn btn-secondary" :disabled="page >= pages || loading" @click="load(page + 1)">{{ label('next') }}</button>
      </template>
      <button class="btn btn-secondary" @click="emit('close')">{{ t('common.close') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { announcementMail, type MailAction, type MailJob } from '@/api/admin/announcementMail'
import { useAppStore } from '@/stores/app'
import { formatDateTime } from '@/utils/format'

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const label = (key: string, args = {}) => t('announcementMail.' + key, args)
const app = useAppStore()
const page = ref(1)
const pages = ref(0)
const jobs = ref<MailJob[]>([])
const busy = ref(false)
const loading = ref(false)
const done = (j: MailJob) => j.sent + j.failed + j.skipped + j.uncertain
function badge(j: MailJob) {
  if (j.failed || j.uncertain || j.status === 'paused') return 'badge-warning'
  return j.status === 'completed' ? 'badge-success' : 'badge-gray'
}
function actions(j: MailJob): MailAction[] {
  if (j.status === 'running' || j.status === 'scheduled') return ['pause', 'cancel']
  if (j.status === 'paused') return ['resume', 'cancel']
  const result: MailAction[] = []
  if (j.status === 'completed' && j.failed) result.push('retry')
  if (j.status === 'completed' && j.uncertain) result.push('retry_uncertain')
  return result
}
let sequence = 0
async function load(number: number) {
  const current = ++sequence
  loading.value = true
  try {
    const result = await announcementMail.jobs(number)
    if (current !== sequence) return
    jobs.value = result.items
    page.value = number
    pages.value = result.pages
  } catch {
    if (current === sequence) app.showError(label('error'))
  } finally {
    if (current === sequence) loading.value = false
  }
}
async function control(job: MailJob, action: MailAction) {
  const prompts: Partial<Record<MailAction, string>> = { cancel: 'cancelPrompt', retry: 'retryPrompt', retry_uncertain: 'uncertainPrompt' }
  const prompt = prompts[action]
  if (busy.value || (prompt && !window.confirm(label(prompt, { id: job.id })))) return
  busy.value = true
  try { await announcementMail.control(job.id, action) }
  catch { app.showError(label('MAIL_ACTION')) }
  finally { busy.value = false; await load(page.value) }
}
let timer: ReturnType<typeof setInterval>
onMounted(() => {
  void load(1)
  timer = setInterval(() => {
    if (!document.hidden && !loading.value && !busy.value &&
        jobs.value.some(j => j.status === 'running' || j.status === 'scheduled' || j.in_flight)) void load(page.value)
  }, 5000)
})
onUnmounted(() => { sequence++; clearInterval(timer) })
</script>
