<template>
  <BaseDialog
    show width="extra-wide"
    :title="label(review ? 'confirm' : source ? 'linked' : 'compose')"
    :close-on-escape="!busy" :show-close-button="!busy"
    @close="emit('close')"
  >
    <div class="grid gap-5 text-sm text-gray-700 dark:text-gray-200 lg:grid-cols-2">
      <section v-if="review" class="space-y-4" aria-live="polite">
        <div class="rounded-xl border border-primary-200 bg-primary-50 p-5 dark:border-primary-800 dark:bg-primary-900/20">
          <h4 class="text-xl font-semibold text-primary-700 dark:text-primary-300">
            {{ label('recipientCount', { count: review.total }) }}
          </h4>
          <p class="mt-2">{{ label(request.audience) }} {{ request.unread_only ? ' · ' + label('unread') : '' }}</p>
          <p v-if="source" class="mt-2 break-words">{{ sourceLabel }}</p>
        </div>
        <p class="break-words text-lg font-semibold">{{ review.subject }}</p>
        <p>{{ request.scheduled_at ? formatDateTime(request.scheduled_at) + ' · ' + zone : label('now') }}</p>
        <p>{{ customPace ? describePace(pace, t) : label('speed', { n: request.per_minute }) }}</p>
        <p class="input-hint">{{ label('snapshot') }}</p>
        <p v-if="!review.smtp_ready" class="notice">
          {{ label('missing') }}
          <a href="/admin/settings#email" target="_blank" rel="noopener" class="underline">{{ t('admin.settings.tabs.email') }} ↗</a>
        </p>
        <p v-if="!review.total" class="notice">{{ label('noRecipients') }}</p>
      </section>

      <form v-else id="mail-editor" class="min-w-0 space-y-4" @submit.prevent="checkRecipients">
        <fieldset :disabled="!!busy" class="min-w-0 space-y-4">
          <div v-if="source" class="rounded-xl bg-primary-50 p-3 dark:bg-primary-900/20">
            <p class="break-words font-semibold">{{ sourceLabel }}</p>
            <p class="input-hint">{{ label('scope') }}</p>
            <label class="mt-2 flex items-center gap-2">
              <input v-model="unread" type="checkbox" class="rounded" />
              {{ label('unread') }}
            </label>
          </div>
          <div>
            <div class="flex items-center justify-between gap-2">
              <label class="input-label" for="mail-to">{{ label('to') }}</label>
              <button type="button" class="chip mb-1" @click="useTemplate">
                <Icon name="mail" size="sm" /> {{ label('template') }}
              </button>
            </div>
            <select id="mail-to" v-model="audience" class="input">
              <option v-for="key in mailAudiences" :key="key" :value="key">{{ label(key) }}</option>
            </select>
            <p class="input-hint">{{ label(audience.startsWith('active') ? 'activeHint' : 'filter') }}</p>
          </div>
          <div v-if="audience === 'selected'" class="space-y-2">
            <div class="flex max-h-32 flex-wrap items-center gap-1 overflow-y-auto">
              <span class="text-xs">{{ label('added', { count: selected.length }) }}</span>
              <button v-for="u in selected" :key="u.id" type="button" class="chip max-w-full" @click="remove(u.id)">
                <span class="truncate">{{ u.email }}</span> ×
              </button>
            </div>
            <input v-model="search" class="input" type="search" :placeholder="label('search')" />
            <div v-if="search.trim()" class="max-h-36 overflow-y-auto rounded-lg border dark:border-dark-600">
              <button v-for="u in options" :key="u.id" type="button"
                class="block w-full truncate px-3 py-2 text-left hover:bg-primary-50 dark:hover:bg-dark-700"
                :disabled="selected.length >= 1000" @click="selected.push(u)">
                + {{ u.email }} {{ u.username }}
              </button>
              <p v-if="!searching && !options.length" class="p-2 text-xs">{{ label('noMatch') }}</p>
            </div>
          </div>
          <div>
            <label for="mail-subject" class="input-label">{{ label('subject') }}</label>
            <input id="mail-subject" ref="subjectField" v-model="content.subject" class="input" required maxlength="200" @focus="inSubject = true" />
          </div>
          <div v-if="needs('new_url') || needs('api_url')" class="grid gap-2 sm:grid-cols-2">
            <label v-if="needs('new_url')" class="block">
              <span class="input-label">{{ label('new_url') }}</span>
              <input v-model.trim="content.new_url" type="url" class="input" required placeholder="https://example.com" />
            </label>
            <label v-if="needs('api_url')" class="block">
              <span class="input-label">{{ label('api_url') }}</span>
              <input v-model.trim="content.api_url" type="url" class="input" required placeholder="https://api.example.com/v1" />
            </label>
          </div>
          <div>
            <label for="mail-body" class="input-label">{{ label('body') }}</label>
            <div class="mb-2 flex flex-wrap items-center gap-1.5">
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ label('insert') }}</span>
              <button v-for="key in variables" :key="key" type="button" class="chip" @click="insert(key)">{{ label(key) }}</button>
            </div>
            <textarea id="mail-body" ref="bodyField" v-model="content.body" class="input font-mono text-sm" rows="8" required @focus="inSubject = false" />
          </div>
          <div class="grid grid-cols-2 gap-3">
            <label>
              <span class="input-label">{{ label('when') }}</span>
              <select v-model="timed" class="input">
                <option :value="false">{{ label('now') }}</option>
                <option :value="true">{{ label('later') }}</option>
              </select>
            </label>
            <label>
              <span class="input-label">{{ label('mode') }}</span>
              <select v-model="customPace" class="input">
                <option :value="true">{{ label('custom') }}</option>
                <option :value="false">{{ label('limit') }}</option>
              </select>
            </label>
          </div>
          <MailPacingFields v-if="customPace" v-model="pace" />
          <label v-else class="block">
            <span class="input-label">{{ label('limit') }} (1–120)</span>
            <input v-model.number="rate" type="number" min="1" max="120" step="1" required class="input" />
          </label>
          <div v-if="timed">
            <input v-model="when" required type="datetime-local" class="input" :aria-label="label('later')" />
            <p class="input-hint">{{ label('zone', { zone }) }}</p>
          </div>
        </fieldset>
      </form>

      <aside class="min-w-0 space-y-4">
        <div class="overflow-hidden rounded-xl border border-gray-200 bg-gray-50 dark:border-dark-600 dark:bg-dark-900">
          <div class="flex items-center justify-between gap-2 px-4 py-3">
            <span class="flex items-center gap-2 font-semibold"><Icon name="eye" size="sm" />{{ label('preview') }}</span>
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ label('sample') }}</span>
          </div>
          <div v-if="shown" class="bg-white text-gray-900">
            <div class="break-words border-b px-5 py-4 text-base font-semibold">{{ shown.subject }}</div>
            <iframe :srcdoc="shown.html" :title="label('preview')" sandbox="" class="h-[370px] w-full border-0" />
          </div>
          <div v-else class="flex min-h-52 flex-col items-center justify-center gap-4 p-7 text-center text-gray-500 dark:text-gray-400">
            <Icon name="mail" size="lg" />
            {{ previewError || label('empty') }}
          </div>
        </div>
        <form v-if="!review" @submit.prevent="sendTest">
          <label for="mail-test" class="input-label">{{ label('testAddress') }}</label>
          <div class="flex gap-2">
            <input id="mail-test" v-model.trim="address" class="input min-w-0 flex-1" type="email" required placeholder="name@example.com" />
            <button class="btn btn-secondary shrink-0" type="submit" :disabled="!!busy || !shown">{{ label('test') }}</button>
          </div>
          <p class="input-hint">{{ label('testHint') }}</p>
        </form>
      </aside>
    </div>
    <template #footer>
      <button class="btn btn-secondary" :disabled="!!busy" @click="review ? review = null : emit('close')">
        {{ review ? label('edit') : t('common.cancel') }}
      </button>
      <button v-if="!review" class="btn btn-primary" form="mail-editor" type="submit"
        :disabled="!!busy || (audience === 'selected' && !selected.length)">
        {{ busy === 'review' ? t('common.loading') : label('review') }}
      </button>
      <button v-else type="button" class="btn btn-primary" :disabled="!!busy || !review.smtp_ready || !review.total" @click="submit">
        {{ busy ? t('common.loading') : label(timed ? 'schedule' : 'send', { count: review.total }) }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { announcementMail, mailAudiences, type MailAudience, type MailContent, type MailPreview, type MailReview, type MailRequest } from '@/api/admin/announcementMail'
import MailPacingFields from './MailPacingFields.vue'
import { describePace, defaultPace, emptyPace } from './mailPacing'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import type { AdminUser, Announcement } from '@/types'
import { formatDateTime, formatDateTimeLocalInput } from '@/utils/format'

const props = defineProps<{ source: Announcement | null; defaultUnread: boolean }>()
const emit = defineEmits<{ close: []; created: [] }>()
const { t, te } = useI18n()
const label = (key: string, args = {}) => t('announcementMail.' + key, args)
const app = useAppStore()
const sourceLabel = computed(() => label('source', { id: props.source?.id, title: props.source?.title }))
const unread = ref(props.defaultUnread)
const audience = ref<MailAudience>('all')
const search = ref('')
const selected = ref<AdminUser[]>([])
const results = ref<AdminUser[]>([])
const searching = ref(false)
const options = computed(() => results.value.filter(u => !selected.value.some(item => item.id === u.id)))
function remove(id: number) {
  selected.value = selected.value.filter(u => u.id !== id)
}

watch([search, audience], ([text, scope], _, cleanup) => {
  results.value = []
  if (!text.trim() || scope !== 'selected') return
  const controller = new AbortController()
  const { signal } = controller
  searching.value = true
  const timer = setTimeout(async () => {
    try {
      const page = await adminAPI.users.list(1, 15, { search: text.trim(), status: 'active', include_subscriptions: false }, { signal })
      if (!signal.aborted) results.value = page.items
    } catch (e) {
      if (!signal.aborted) app.showError(errorText(e))
    } finally {
      if (!signal.aborted) searching.value = false
    }
  }, 250)
  cleanup(() => { clearTimeout(timer); controller.abort() })
})

const content = reactive<MailContent>({ subject: props.source?.title ?? '', body: props.source?.content ?? '', new_url: '', api_url: '' })
const variables = ['username', 'site_name', 'new_url', 'api_url']
const token = (key: string) => '{{' + key + '}}'
const needs = (key: string) => (content.subject + content.body).includes(token(key))
const subjectField = ref<HTMLInputElement>()
const bodyField = ref<HTMLTextAreaElement>()
const inSubject = ref(false)
function useTemplate() {
  if ((content.subject || content.body) && !window.confirm(label('overwrite'))) return
  const values = { name: token('username'), site: token('site_name'), url: token('new_url'), api: token('api_url') }
  content.subject = label('templateTitle', values)
  content.body = label('templateBody', values)
}
async function insert(key: string) {
  const field = inSubject.value ? subjectField.value : bodyField.value
  if (!field) return
  const target = inSubject.value ? 'subject' : 'body'
  const old = content[target]
  const start = field.selectionStart ?? old.length
  content[target] = old.slice(0, start) + token(key) + old.slice(field.selectionEnd ?? start)
  await nextTick()
  field.focus()
  const pos = start + token(key).length
  field.setSelectionRange(pos, pos)
}
const message = computed<MailContent>(() => ({
  ...content, new_url: needs('new_url') ? content.new_url : '', api_url: needs('api_url') ? content.api_url : ''
}))
const rate = ref(30)
const customPace = ref(true)
const pace = ref(defaultPace())
const start = props.source?.starts_at ? new Date(props.source.starts_at).getTime() : 0
const timed = ref(start > Date.now())
const when = ref(timed.value ? formatDateTimeLocalInput(Math.ceil(start / 60000) * 60) : '')
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone
const request = computed<MailRequest>(() => ({
  ...message.value, audience: audience.value, user_ids: audience.value === 'selected' ? selected.value.map(u => u.id) : undefined,
  announcement_id: props.source?.id, unread_only: !!props.source && unread.value, per_minute: customPace.value ? 60 : rate.value,
  ...(customPace.value ? pace.value : emptyPace()),
  scheduled_at: timed.value && when.value ? new Date(when.value).toISOString() : undefined
}))
const busy = ref('')
const address = ref('')
const preview = ref<MailPreview | null>(null)
const review = ref<MailReview | null>(null)
const shown = computed(() => review.value ?? preview.value)
const previewError = ref('')
function errorText(error: unknown) {
  const e = error as { reason?: string; message?: string }
  return e.reason && te('announcementMail.' + e.reason) ? label(e.reason) : e.message || label('error')
}

watch(message, (value, _, cleanup) => {
  preview.value = null
  previewError.value = ''
  if (!value.subject.trim() || !value.body.trim()) return
  if ((needs('new_url') && !value.new_url) || (needs('api_url') && !value.api_url)) {
    previewError.value = label('addresses')
    return
  }
  const controller = new AbortController()
  const timer = setTimeout(async () => {
    try {
      const rendered = await announcementMail.preview(value, controller.signal)
      if (!controller.signal.aborted) preview.value = rendered
    } catch (e) {
      if (!controller.signal.aborted) previewError.value = errorText(e)
    }
  }, 350)
  cleanup(() => { clearTimeout(timer); controller.abort() })
}, { immediate: true })

async function run(action: string, fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = action
  try { await fn() } catch (e) { app.showError(errorText(e)) } finally { busy.value = '' }
}
function sendTest() {
  return run('test', async () => {
    await announcementMail.test(message.value, address.value)
    app.showSuccess(label('tested'))
  })
}
function checkRecipients() {
  return run('review', async () => {
    review.value = await announcementMail.review(request.value)
  })
}
function submit() {
  const confirmed = review.value
  if (!confirmed?.smtp_ready || !confirmed.total) return
  return run('submit', async () => {
    const job = await announcementMail.submit(request.value, confirmed)
    app.showSuccess(label('created', { id: job.id }))
    emit('created')
  })
}
</script>

<style scoped>
.chip {
  @apply inline-flex items-center gap-1 rounded-lg border border-primary-100 bg-primary-50 px-2 py-1 text-xs font-medium text-primary-700 transition hover:bg-primary-100 dark:border-primary-800 dark:bg-primary-900/20 dark:text-primary-300 dark:hover:bg-primary-900/40;
}
.notice {
  @apply rounded-xl bg-amber-50 p-3 text-amber-800 dark:bg-amber-900/30 dark:text-amber-200;
}
</style>
