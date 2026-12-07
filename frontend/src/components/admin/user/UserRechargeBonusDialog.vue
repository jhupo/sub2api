<template>
  <BaseDialog :show="true" :title="t('rechargeBonus.issue')" width="normal" @close="close">
    <form id="issue-recharge-bonus" class="space-y-5" @submit.prevent="submit">
      <fieldset class="space-y-2">
        <legend class="input-label">{{ t('rechargeBonus.recipients') }}</legend>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="scope" type="radio" value="selected" :disabled="!selectedIds.length" />
          {{ t('rechargeBonus.selected', { n: selectedIds.length }) }}
        </label>
        <label class="flex items-center gap-2 text-sm">
          <input v-model="scope" type="radio" value="all" />
          {{ t('rechargeBonus.allExisting') }}
        </label>
      </fieldset>
      <div class="grid grid-cols-2 gap-4">
        <label class="input-label">{{ t('rechargeBonus.uses') }}
          <input v-model.number="uses" required type="number" min="1" step="1" class="input mt-1" />
        </label>
        <label class="input-label">{{ t('rechargeBonus.percent') }}
          <input v-model.number="percent" required type="number" min="1" step="1" class="input mt-1" />
        </label>
      </div>
      <label class="block input-label">{{ t('rechargeBonus.deadline') }}
        <input v-model="deadline" required type="datetime-local" class="input mt-1" />
      </label>
      <p class="input-hint">{{ t('rechargeBonus.issueHint', { zone }) }}</p>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    </form>
    <template #footer>
      <button class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
      <button form="issue-recharge-bonus" type="submit" class="btn btn-primary" :disabled="!valid || saving">{{ t('rechargeBonus.issue') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { adminPaymentAPI } from '@/api/admin/payment'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ selectedIds: number[] }>()
const emit = defineEmits<{ close: []; issued: [] }>()
const { t } = useI18n()
const app = useAppStore()
const scope = ref(props.selectedIds.length ? 'selected' : '')
const uses = ref(1)
const percent = ref(10)
const deadline = ref('')
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone
const saving = ref(false)
const error = ref('')
const valid = computed(() => (scope.value === 'all' || (scope.value === 'selected' && props.selectedIds.length > 0))
  && Number.isInteger(uses.value) && uses.value > 0 && Number.isInteger(percent.value) && percent.value > 0
  && new Date(deadline.value).getTime() > Date.now())
let lastPayload = ''
let operationKey = ''

function close() { if (!saving.value) emit('close') }

async function submit() {
  if (!valid.value || saving.value) return
  saving.value = true
  error.value = ''
  try {
    const payload = {
      all_users: scope.value === 'all',
      user_ids: scope.value === 'selected' ? props.selectedIds : [],
      percent: percent.value,
      uses: uses.value,
      expires_at: new Date(deadline.value).toISOString(),
    }
    const serialized = JSON.stringify(payload)
    if (lastPayload !== serialized) {
      operationKey = globalThis.crypto?.randomUUID?.() ?? `recharge-${Date.now()}-${Math.random().toString(36).slice(2)}`
      lastPayload = serialized
    }
    const { data } = await adminPaymentAPI.issueRechargeBonus(payload, operationKey)
    app.showSuccess(t('rechargeBonus.issued', { n: data.recipients }))
    emit('issued')
    emit('close')
  } catch (err) {
    error.value = (err as { message?: string })?.message || t('common.error')
  } finally {
    saving.value = false
  }
}
</script>
