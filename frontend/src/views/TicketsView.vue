<template>
  <AppLayout>
    <main class="mx-auto space-y-6 py-3 text-gray-900 dark:text-gray-100" :class="staff ? 'max-w-5xl' : 'max-w-3xl'">
      <header class="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 class="text-2xl font-bold tracking-tight">{{ label(staff ? 'admin' : 'title') }}</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ label(staff ? 'adminDescription' : 'description') }}</p>
        </div>
        <button v-if="!staff" class="btn btn-primary" @click="creating = true"><Icon name="plus" size="sm" />{{ label('new') }}</button>
        <button v-else class="btn btn-secondary" :disabled="loading" @click="load(page)"><Icon name="refresh" size="sm" />{{ label('refresh') }}</button>
      </header>
      <div v-if="staff || items.length || filter || query || searched" class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap gap-1 rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
          <button v-for="key in ['', ...statuses]" :key="key" class="rounded-lg px-3 py-1.5 text-sm"
            :aria-pressed="filter === key" :class="filter === key ? 'bg-white font-medium text-primary-700 shadow-sm dark:bg-dark-600 dark:text-primary-300' : 'text-gray-500 dark:text-gray-400'"
            @click="filter = key; load(1)">{{ label(key || 'all') }}</button>
        </div>
        <form class="flex min-w-0 flex-1 gap-2 sm:max-w-sm" @submit.prevent="load(1)">
          <input v-model.trim="query" type="search" maxlength="160" class="input min-w-0" :aria-label="label('search')" :placeholder="label(staff ? 'adminSearch' : 'search')" @search="load(1)" />
          <button class="btn btn-secondary" :aria-label="label('search')"><Icon name="search" /></button>
        </form>
      </div>
      <div v-if="failed" class="py-10 text-center" role="alert">
        <p class="mb-3 text-sm text-red-500">{{ label('error') }}</p>
        <button class="btn btn-secondary" @click="load(page)">{{ label('refresh') }}</button>
      </div>
      <p v-else-if="loading && !items.length" role="status" class="py-10 text-center text-gray-500">{{ t('common.loading') }}</p>
      <div v-else-if="!items.length" class="flex flex-col items-center rounded-xl border border-dashed border-gray-300 bg-white px-6 py-10 text-center dark:border-dark-600 dark:bg-dark-800">
        <Icon name="chatBubble" class="mb-3 text-gray-400" size="lg" />
        <h2 class="text-sm font-medium">{{ label(filter || searched ? 'noResults' : 'empty') }}</h2>
        <p v-if="!staff && !filter && !searched" class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ label('emptyHint') }}</p>
      </div>
      <div v-else class="divide-y divide-gray-100 overflow-hidden rounded-xl border border-gray-200 bg-white dark:divide-dark-600 dark:border-dark-600 dark:bg-dark-800">
        <button v-for="item in items" :key="item.id" class="flex w-full items-center gap-3 p-4 text-left hover:bg-gray-50 dark:hover:bg-dark-700" @click="open(item.id)">
          <span class="min-w-0 flex-1">
            <span class="mb-1 block truncate font-semibold">{{ item.title }}</span>
            <span class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
              <span>#{{ item.id }}</span><span>{{ label(item.category) }}</span>
              <span v-if="staff" class="break-all">{{ item.email }}</span>
              <span>{{ label('updated') }} {{ formatDateTimeToMinute(item.updated_at) }}</span>
            </span>
          </span>
          <span class="ticket-status" :class="item.status">{{ label(item.status) }}</span>
          <Icon name="chevronRight" size="sm" class="text-gray-400" />
        </button>
      </div>
      <div v-if="pages > 1" class="flex items-center justify-center gap-3 text-sm">
        <button class="btn btn-secondary" :disabled="page <= 1 || loading" @click="load(page - 1)">{{ label('prev') }}</button>
        {{ page }} / {{ pages }}
        <button class="btn btn-secondary" :disabled="page >= pages || loading" @click="load(page + 1)">{{ label('next') }}</button>
      </div>
    </main>

    <BaseDialog :show="creating" :title="label('new')" :close-on-click-outside="false" @close="dismiss">
      <form id="new-ticket" class="space-y-4" @submit.prevent="create">
        <label class="block"><span class="input-label">{{ label('subject') }}</span>
          <input v-model="form.title" class="input" required maxlength="120" :placeholder="label('titleHint')" />
        </label>
        <div class="grid gap-4 sm:grid-cols-5">
          <label class="block sm:col-span-2"><span class="input-label">{{ label('category') }}</span>
            <select v-model="form.category" class="input"><option v-for="cat in categories" :key="cat" :value="cat">{{ label(cat) }}</option></select>
          </label>
          <label class="block sm:col-span-3"><span class="input-label">{{ label('request') }}</span>
            <input v-model="form.request_id" class="input" maxlength="128" :placeholder="label('requestHint')" />
          </label>
        </div>
        <label class="block"><span class="input-label">{{ label('descriptionLabel') }}</span>
          <textarea v-model="form.body" class="input" rows="7" maxlength="5000" required :placeholder="label('bodyHint')" />
        </label>
        <p class="input-hint">{{ label('sensitive') }}</p>
      </form>
      <template #footer>
        <button class="btn btn-secondary" :disabled="saving" @click="dismiss">{{ label('cancel') }}</button>
        <button class="btn btn-primary" form="new-ticket" :disabled="saving || !form.title.trim() || !form.body.trim()">{{ label('submit') }}</button>
      </template>
    </BaseDialog>

    <BaseDialog :show="!!ticket" width="wide" :title="'#' + ticket?.id + ' · ' + (ticket?.title || '')" :close-on-click-outside="false" @close="dismiss">
      <section v-if="ticket" class="space-y-5 text-sm text-gray-800 dark:text-gray-100">
        <div class="flex flex-wrap items-center gap-3 text-xs text-gray-500 dark:text-gray-400">
          <span class="ticket-status" :class="ticket.status">{{ label(ticket.status) }}</span>
          <span>{{ label(ticket.category) }}</span>
          <span v-if="staff" class="break-all">#{{ ticket.user_id }} · {{ ticket.email }}</span>
          <code v-if="ticket.request_id" class="break-all">{{ ticket.request_id }}</code>
          <button class="ml-auto p-1" :aria-label="label('refresh')" :disabled="saving" @click="open(ticket.id)"><Icon name="refresh" size="sm" /></button>
        </div>
        <div ref="thread" class="max-h-[42vh] space-y-4 overflow-y-auto pr-2">
          <article v-for="msg in ticket.messages" :key="msg.id" class="rounded-xl p-4" :class="msg.from_staff ? 'bg-primary-50 dark:bg-primary-900/25' : 'bg-gray-50 dark:bg-dark-700'">
            <header class="mb-2 flex flex-wrap items-center gap-2 text-xs">
              <strong :class="msg.from_staff ? 'text-primary-700 dark:text-primary-300' : ''">{{ label(msg.from_staff ? 'staff' : staff ? 'user' : 'self') }}</strong>
              <time class="text-gray-500 dark:text-gray-400">{{ formatDateTimeToMinute(msg.created_at) }}</time>
            </header>
            <p class="whitespace-pre-wrap break-words leading-relaxed">{{ msg.body }}</p>
          </article>
        </div>
        <label v-if="ticket.status !== 'closed'" class="block">
          <span class="input-label">{{ label(staff ? 'reply' : 'add') }}</span>
          <textarea v-model="reply" class="input" rows="4" maxlength="5000" :disabled="saving" :placeholder="label('paste')" />
          <span class="input-hint">{{ label('sensitive') }}</span>
        </label>
      </section>
      <template #footer>
        <template v-if="ticket">
          <button v-if="ticket.status === 'closed'" class="btn btn-secondary" :disabled="saving" @click="update('reopen')">{{ label('reopen') }}</button>
          <template v-else>
            <button class="btn btn-secondary" :disabled="saving" @click="update('close')">{{ label('close') }}</button>
            <button class="btn btn-primary" :disabled="!reply.trim() || saving" @click="update('reply')">{{ label(staff ? 'send' : 'add') }}</button>
          </template>
        </template>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { ticketAPI, categories, statuses, type Ticket, type TicketAction, type TicketForm } from '@/api/tickets'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ staff: boolean }>()
const { t } = useI18n()
const route = useRoute()
const app = useAppStore()
const label = (key: string) => t('tickets.' + key)
const blank = (): TicketForm => ({ title: '', category: 'api', request_id: '', body: '' })
const form = ref(blank())
const items = ref<Ticket[]>([])
const ticket = ref<Ticket>()
const thread = ref<HTMLElement>()
const page = ref(1)
const pages = ref(0)
const query = ref('')
const searched = ref('')
const filter = ref('')
const reply = ref('')
const creating = ref(false)
const loading = ref(false)
const failed = ref(false)
const saving = ref(false)
let listSeq = 0
let detailSeq = 0

async function load(n: number) {
  const seq = ++listSeq
  loading.value = true
  failed.value = false
  searched.value = query.value
  try {
    const data = await ticketAPI(props.staff).list(n, filter.value, searched.value)
    if (seq !== listSeq) return
    page.value = n
    pages.value = data.pages
    items.value = data.items
  } catch {
    if (seq === listSeq) failed.value = true
  } finally {
    if (seq === listSeq) loading.value = false
  }
}
function dismiss() {
  if (saving.value) return
  detailSeq++
  ticket.value = undefined
  reply.value = ''
  creating.value = false
}
async function open(id: number) {
  const seq = ++detailSeq
  try {
    const data = await ticketAPI(props.staff).detail(id)
    if (seq !== detailSeq) return
    if (ticket.value?.id !== id) reply.value = ''
    ticket.value = data
    await nextTick()
    if (thread.value) thread.value.scrollTop = thread.value.scrollHeight
  } catch { if (seq === detailSeq) app.showError(label('error')) }
}
async function create() {
  if (saving.value || props.staff || !form.value.title.trim() || !form.value.body.trim()) return
  saving.value = true
  try {
    const { id } = await ticketAPI(false).create(form.value)
    form.value = blank()
    creating.value = false
    filter.value = query.value = ''
    app.showSuccess(label('created'))
    await Promise.all([load(1), open(id)])
  } catch { app.showError(label('error')) }
  finally { saving.value = false }
}
async function update(action: TicketAction) {
  if (!ticket.value || saving.value || (action === 'reply' && !reply.value.trim())) return
  if (action === 'close' && !window.confirm(label('closeConfirm'))) return
  const id = ticket.value.id
  saving.value = true
  try {
    await ticketAPI(props.staff).update(id, action, action === 'reply' ? reply.value : '')
    reply.value = ''
    app.showSuccess(label('saved'))
    await Promise.all([load(1), open(id)])
  } catch (e) {
    if ((e as { reason?: string }).reason === 'TICKET_STATE') {
      app.showError(label('changed'))
      await open(id)
    } else app.showError(label('error'))
  } finally { saving.value = false }
}
watch(() => props.staff, () => {
  dismiss()
  items.value = []
  filter.value = query.value = ''
  creating.value = !props.staff && route.query.new === '1'
  void load(1)
}, { immediate: true })
</script>

<style scoped>
.ticket-status { @apply inline-flex shrink-0 items-center rounded-full px-2.5 py-1 text-xs font-medium; }
.pending { @apply bg-amber-50 text-amber-800 dark:bg-amber-900/30 dark:text-amber-300; }
.replied { @apply bg-emerald-50 text-emerald-800 dark:bg-emerald-900/30 dark:text-emerald-300; }
.closed { @apply bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400; }
</style>
