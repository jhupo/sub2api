<template>
  <div class="space-y-3 rounded-xl border border-gray-200 bg-gray-50/60 p-3 dark:border-dark-600 dark:bg-dark-900/30">
    <div class="flex items-center justify-between gap-3">
      <span class="text-sm font-medium">{{ t('announcementMail.batch') }}</span>
      <Toggle :model-value="batched" :aria-label="t('announcementMail.batch')" @update:model-value="toggle" />
    </div>
    <div class="grid gap-3" :class="{ 'sm:grid-cols-3': batched }">
      <label v-for="field in fields" :key="field.key" class="block">
        <span class="input-label">{{ t('announcementMail.' + field.key) }}</span>
        <input :value="Number.isFinite(modelValue[field.key]) ? modelValue[field.key] : null" class="input" required type="number" step="1" min="1" :max="field.max"
          @input="update(field.key, $event)" />
      </label>
    </div>
    <p class="input-hint">{{ validPace(modelValue) ? describePace(modelValue, t) : t('announcementMail.invalidPace') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Toggle from '@/components/common/Toggle.vue'
import type { MailPacing } from '@/api/admin/announcementMail'
import { defaultPace, describePace, validPace } from './mailPacing'

const props = defineProps<{ modelValue: MailPacing }>()
const emit = defineEmits<{ 'update:modelValue': [value: MailPacing] }>()
const { t } = useI18n()
const batched = ref(props.modelValue.batch_size !== 0 || props.modelValue.batch_pause_seconds !== 0)
watch(() => props.modelValue, value => {
  batched.value = value.batch_size !== 0 || value.batch_pause_seconds !== 0
})
const fields = computed(() => {
  const all = [
    { key: 'interval_seconds', max: 86400 },
    { key: 'batch_size', max: 10000 },
    { key: 'batch_pause_seconds', max: 604800 }
  ] as const
  return batched.value ? all : all.slice(0, 1)
})
function update(key: keyof MailPacing, event: Event) {
  emit('update:modelValue', { ...props.modelValue, [key]: (event.target as HTMLInputElement).valueAsNumber })
}
function toggle(enabled: boolean) {
  batched.value = enabled
  const defaults = defaultPace()
  emit('update:modelValue', {
    ...props.modelValue,
    batch_size: enabled ? defaults.batch_size : 0,
    batch_pause_seconds: enabled ? defaults.batch_pause_seconds : 0
  })
}
</script>
