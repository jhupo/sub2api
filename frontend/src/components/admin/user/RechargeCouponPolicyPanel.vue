<template>
  <section class="space-y-4 text-gray-900 dark:text-white" data-testid="coupon-policy">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="font-medium">{{ label('policy') }}</h3>
        <p class="input-hint">{{ label('policyHint') }}</p>
      </div>
      <button v-if="form" type="button" class="btn btn-primary btn-sm" :disabled="saving || !dirty || !valid" @click="save">
        {{ saving ? t('common.saving') : label('savePolicy') }}
      </button>
      <button v-else-if="error" type="button" class="btn btn-secondary" @click="load">{{ t('common.refresh') }}</button>
    </div>
    <p v-if="error" class="text-sm text-red-500" role="alert">{{ error }}</p>
    <fieldset v-if="form" :disabled="saving" class="space-y-4" @keydown.enter="preventSettingsSubmit">
      <div class="grid gap-4 xl:grid-cols-2">
        <div v-for="rule in rules" :key="rule.name" class="rounded-xl border p-4"
          :class="form[rule.enabled] ? 'border-primary-300 bg-primary-50/30 dark:border-primary-800 dark:bg-primary-900/10' : 'border-gray-200 dark:border-dark-600'">
          <div class="flex items-center justify-between gap-2">
            <h4 class="text-sm font-semibold">{{ label(rule.name) }}</h4>
            <Toggle v-model="form[rule.enabled]" :aria-label="label(rule.name)" />
          </div>
          <p class="input-hint min-h-10">{{ label(rule.name + 'Hint') }}</p>
          <div class="mt-3 grid grid-cols-2 gap-3" :class="{ 'sm:grid-cols-3': rule.name === 'inactiveRule' }">
            <label v-if="rule.name === 'inactiveRule'" class="col-span-2 sm:col-span-1">
              <span class="input-label">{{ label('inactiveDays') }}</span>
              <input v-model.number="form.inactive_days" class="input" type="number" min="1" max="3650" />
            </label>
            <label>
              <span class="input-label">{{ label('percent') }}</span>
              <input v-model.number="form[rule.percent]" class="input" type="number" min="1" max="10000" />
            </label>
            <label>
              <span class="input-label">{{ label('validDays') }}</span>
              <input v-model.number="form[rule.days]" class="input" type="number" min="1" max="3650" />
            </label>
          </div>
        </div>
      </div>
      <div class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-600">
        <div v-for="key in notifications" :key="key" class="flex items-center justify-between gap-4">
          <div>
            <div class="text-sm font-medium">{{ label(key) }}</div>
            <p class="input-hint">{{ label(key + 'Hint') }}</p>
          </div>
          <Toggle v-model="form[key]" :aria-label="label(key)" />
        </div>
        <template v-if="form.issue_email || form.expiry_email">
          <p class="input-hint">{{ label('policyMailHint') }}
            <a href="/admin/settings#email" target="_blank" rel="noopener" class="text-primary-600 underline">{{ t('admin.settings.tabs.email') }} ↗</a>
          </p>
          <MailPacingFields :model-value="form" @update:model-value="updatePace" />
        </template>
      </div>
      <p v-if="!valid" class="text-sm text-red-500">{{ label('invalidPolicy') }}</p>
      <p v-else-if="dirty" class="text-sm text-amber-600 dark:text-amber-400">{{ label('dirtyPolicy') }}</p>
    </fieldset>
    <p v-else-if="!error" class="input-hint">{{ t('common.loading') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { couponPolicy, type CouponPolicy } from '@/api/admin/rechargeCouponPolicy'
import type { MailPacing } from '@/api/admin/announcementMail'
import { useAppStore } from '@/stores'
import Toggle from '@/components/common/Toggle.vue'
import MailPacingFields from '../announcements/MailPacingFields.vue'
import { validPace } from '../announcements/mailPacing'

const { t } = useI18n()
const label = (key: string) => t('announcementMail.' + key)
const app = useAppStore()
const form = ref<CouponPolicy>()
const initial = ref('')
const error = ref('')
const saving = ref(false)
const rules = [
  { name: 'signupRule', enabled: 'signup_enabled', percent: 'signup_percent', days: 'signup_days' },
  { name: 'inactiveRule', enabled: 'inactive_enabled', percent: 'inactive_percent', days: 'inactive_valid_days' }
] as const
const notifications = ['issue_email', 'expiry_email'] as const
const dirty = computed(() => JSON.stringify(form.value) !== initial.value)
const valid = computed(() => {
  const f = form.value
  const integer = (v: number, max: number) => Number.isInteger(v) && v > 0 && v <= max
  return f && validPace(f) && integer(f.inactive_days, 3650) &&
    rules.every(rule => integer(f[rule.days], 3650) && integer(f[rule.percent], 10000))
})
function preventSettingsSubmit(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement) event.preventDefault()
}
function updatePace(p: MailPacing) {
  if (form.value) Object.assign(form.value, p)
}
async function load() {
  error.value = ''
  try {
    form.value = await couponPolicy.get()
    initial.value = JSON.stringify(form.value)
  } catch { error.value = label('error') }
}
async function save() {
  if (!valid.value || !form.value || saving.value) return
  const old: CouponPolicy = JSON.parse(initial.value)
  const f = form.value
  if ((f.inactive_enabled && (!old.inactive_enabled || old.inactive_days > f.inactive_days) ||
      f.expiry_email && !old.expiry_email) && !window.confirm(label('policyConfirm'))) return
  saving.value = true
  error.value = ''
  try {
    form.value = await couponPolicy.save(f)
    initial.value = JSON.stringify(form.value)
    app.showSuccess(label('savedPolicy'))
  } catch { error.value = label('error') }
  finally { saving.value = false }
}
onMounted(load)
</script>
