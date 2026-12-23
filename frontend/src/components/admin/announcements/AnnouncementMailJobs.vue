<template>
  <BaseDialog show width="wide" :title="label('jobs')" @close="emit('close')">
    <div class="space-y-4 text-sm text-gray-700 dark:text-gray-200">
      <div class="flex items-center justify-between gap-2">
        <p class="input-hint">{{ label('details') }}
          <a href="/admin/settings#email" target="_blank" rel="noopener" class="ml-1 text-primary-600 underline">{{ label('channels') }} ↗</a>
        </p>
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
              {{ formatDateTime(job.scheduled_at) }} · {{ label(job.coupon_event || job.audience) }}
              <template v-if="job.announcement_id"> · #{{ job.announcement_id }}</template>
              <template v-if="job.unread_only"> · {{ label('unread') }}</template>
              · {{ job.interval_seconds ? describePace(job, t) : label('speed', { n: job.per_minute }) }}
            </p>
          </div>
          <span class="badge" :class="badge(job)">{{ label(jobStatus(job)) }}</span>
        </div>
        <div class="flex items-center gap-3">
          <div class="h-2 flex-1 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
            <div class="h-full rounded-full bg-primary-500 transition-all" :style="{ width: done(job) / job.total * 100 + '%' }" />
          </div>
          <span class="text-xs tabular-nums">{{ done(job) }} / {{ job.total }}</span>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap gap-3 text-xs">
            <button type="button" class="text-emerald-600 enabled:underline enabled:underline-offset-4 dark:text-emerald-400" :disabled="!job.sent" @click="inspect(job, 'sent', 1)">{{ label('sent') }} {{ job.sent }}</button>
            <button v-for="state in states" :key="state" type="button" :disabled="!numberOf(job, state)"
              class="disabled:text-gray-400 enabled:underline enabled:underline-offset-4"
              :class="state === 'failed' ? 'text-red-500' : 'text-primary-600 dark:text-primary-400'"
              @click="inspect(job, state, 1)">
              {{ label(state) }} {{ numberOf(job, state) }}
            </button>
          </div>
          <div class="flex flex-wrap gap-2">
            <button v-for="action in actions(job)" :key="action" class="btn btn-secondary px-3 py-1 text-xs"
              :class="{ 'text-red-500': action === 'cancel' }" :disabled="busy" @click="control(job, action)">{{ label(action) }}</button>
          </div>
        </div>
        <p v-if="job.status === 'running' && !job.in_flight" class="input-hint">
          <span v-if="waiting(job)" class="block text-amber-600">{{ label('waitingHint') }}</span>
          {{ label('nextSend') }} {{ formatDateTime(job.next_send_at) }}
        </p>
        <section v-if="detail?.id === job.id" class="rounded-lg bg-gray-50 p-3 dark:bg-dark-900">
          <div class="mb-2 flex items-center justify-between">
            <strong>{{ label(detail.state) }} · {{ detail.total }}</strong>
            <button class="text-xs" @click="detail = undefined">{{ t('common.close') }}</button>
          </div>
          <div v-for="user in detail.items" :key="user.user_id" class="flex flex-wrap items-center gap-2 border-t py-2 text-xs dark:border-dark-700">
            <span>#{{ user.user_id }}</span>
            <span class="min-w-0 flex-1 break-all">{{ user.email || label('changedAddress') }}</span>
            <span>{{ user.status === 'sending' ? label('running') : label('attempts', { n: user.attempts }) }}</span>
            <p v-if="user.channel || user.reason" class="w-full break-words leading-5" :class="user.reason ? 'text-amber-700 dark:text-amber-300' : 'text-gray-500'">
              {{ diagnose(user.channel, user.stage, user.code, user.reason) }}
            </p>
          </div>
          <div v-if="detail.pages > 1" class="mt-2 flex items-center justify-end gap-3">
            <button :disabled="detail.page <= 1" class="btn btn-secondary btn-sm" @click="inspect(job, detail.state, detail.page - 1)">{{ label('back') }}</button>
            {{ detail.page }} / {{ detail.pages }}
            <button :disabled="detail.page >= detail.pages" class="btn btn-secondary btn-sm" @click="inspect(job, detail.state, detail.page + 1)">{{ label('next') }}</button>
          </div>
        </section>
        <form v-if="editing?.id === job.id" class="space-y-3 rounded-lg border border-primary-200 p-4 dark:border-primary-800"
          @submit.prevent="execute(job, editing.action, pace)">
          <h5 class="font-semibold">{{ label(editing.action) }} · {{ label('sendCount', { n: expected(job, editing.action) }) }}</h5>
          <p class="input-hint">{{ label('retryHint') }}</p>
          <p v-if="editing.action === 'retry_uncertain'" class="text-sm text-amber-600">{{ label('uncertainPrompt', { id: job.id }) }}</p>
          <MailPacingFields v-model="pace" />
          <div class="flex flex-wrap justify-end gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="busy" @click="editing = null">{{ t('common.cancel') }}</button>
            <button type="submit" class="btn btn-primary btn-sm" :disabled="busy || !validPace(pace) || !expected(job, editing.action)">
              {{ label('confirmAction', { n: expected(job, editing.action) }) }}
            </button>
          </div>
        </form>
        <p v-if="job.uncertain" class="input-hint">{{ label('unconfirmed') }}</p>
        <p v-if="job.last_error && job.last_error !== 'unconfirmed' && (job.failed || job.status === 'running' || job.status === 'paused' || job.last_error === 'inactive')" class="rounded-lg bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-800 dark:bg-amber-950/30 dark:text-amber-200">
          {{ diagnose(job.last_channel, job.last_stage, job.last_code, job.last_error) }}
        </p>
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
import type { BasePaginationResponse } from '@/types'
import type { MailPacing, MailRecipient } from '@/api/admin/announcementMail'
import { defaultPace, describePace, validPace } from './mailPacing'
import MailPacingFields from './MailPacingFields.vue'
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
const waiting = (j: MailJob) => j.status === 'running' && !!j.channel_wait_until && Date.parse(j.channel_wait_until) > Date.now()
const jobStatus = (j: MailJob) => waiting(j) ? 'waitingChannel' : j.status === 'completed' && j.failed ? (j.sent ? 'partialFailure' : 'deliveryFailed') : j.status
const diagnose = (channel?: string, stage?: string, code?: number, reason?: string) =>
  [channel, stage && label('stage_' + stage), code && 'SMTP ' + code, reason && label(reason)].filter(Boolean).join(' · ')
function badge(j: MailJob) {
  if (waiting(j) || j.failed || j.uncertain || j.status === 'paused') return 'badge-warning'
  return j.status === 'completed' ? 'badge-success' : 'badge-gray'
}
function actions(j: MailJob): MailAction[] {
  if (j.status === 'running' || j.status === 'scheduled') return ['pause', 'cancel']
  if (j.status === 'paused') return ['resume', 'cancel']
  if (j.in_flight) return []
  if (j.status === 'cancelled' && j.total > done(j)) {
    return j.failed ? ['recover', 'continue_pending'] : ['continue_pending']
  }
  const result: MailAction[] = []
  if (j.failed) result.push('retry')
  if (j.uncertain) result.push('retry_uncertain')
  return result
}
let sequence = 0
async function load(number: number) {
  const current = ++sequence
  if (page.value !== number) { editing.value = null; detailSequence++; detail.value = undefined }
  loading.value = true
  try {
    const result = await announcementMail.jobs(number)
    if (current !== sequence) return
    jobs.value = result.items
    if (editing.value && !result.items.some(j => j.id === editing.value?.id && actions(j).includes(editing.value.action))) editing.value = null
    page.value = number
    pages.value = result.pages
  } catch {
    if (current === sequence) app.showError(label('error'))
  } finally {
    if (current === sequence) loading.value = false
  }
}
const states = ['failed', 'pending', 'skipped', 'uncertain'] as const
type RecipientState = typeof states[number] | 'sent'
const numberOf = (j: MailJob, state: RecipientState) => state === 'pending' ? j.total - done(j) : j[state]
const detail = ref<BasePaginationResponse<MailRecipient> & { id: number; state: RecipientState }>()
const editing = ref<{ id: number; action: MailAction } | null>(null)
const pace = ref(defaultPace())
let detailSequence = 0
async function inspect(job: MailJob, state: RecipientState, page: number) {
  const current = ++detailSequence
  try {
    const data = await announcementMail.recipients(job.id, state, page)
    if (current === detailSequence) detail.value = { ...data, id: job.id, state }
  } catch { app.showError(label('error')) }
}
function expected(j: MailJob, action: MailAction) {
  if (action === 'retry_uncertain') return j.uncertain
  if (action === 'retry') return j.failed
  return numberOf(j, 'pending') + (action === 'recover' ? j.failed : 0)
}
function control(job: MailJob, action: MailAction) {
  if (busy.value) return
  if (action === 'cancel' || action === 'pause') {
    if (action === 'cancel' && !window.confirm(label('cancelPrompt', { id: job.id }))) return
    void execute(job, action)
    return
  }
  pace.value = job.interval_seconds
    ? { interval_seconds: job.interval_seconds, batch_size: job.batch_size, batch_pause_seconds: job.batch_pause_seconds }
    : { ...defaultPace(), interval_seconds: Math.max(10, Math.ceil(60 / job.per_minute)) }
  editing.value = { id: job.id, action }
}
async function execute(job: MailJob, action: MailAction, pacing?: MailPacing) {
  if (busy.value || (pacing && !validPace(pacing))) return
  busy.value = true
  try {
    await announcementMail.control(job.id, action, pacing)
    app.showSuccess(label(action === 'pause' || action === 'cancel' ? 'jobUpdated' : 'jobQueued'))
    editing.value = null
    detailSequence++
    detail.value = undefined
  } catch { app.showError(label('MAIL_ACTION')) }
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
