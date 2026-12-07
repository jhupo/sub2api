<template>
  <BaseDialog :show="true" :title="t('rechargeBonus.title')" width="normal" @close="emit('close')">
    <p class="mb-4 text-sm text-gray-600 dark:text-gray-300">{{ user.email }}</p>
    <p v-if="loading">{{ t('common.loading') }}</p>
    <p v-else-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <p v-else-if="!coupons.length" class="text-sm text-gray-500">{{ t('rechargeBonus.empty') }}</p>
    <ul v-else class="space-y-3">
      <li v-for="coupon in coupons" :key="coupon.id" class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
        <div class="flex items-start justify-between gap-3">
          <div>
            <p class="text-sm font-semibold">{{ t('rechargeBonus.offer', { percent: coupon.percent, n: coupon.remaining_uses }) }}</p>
            <p class="mt-1 text-xs text-gray-500">{{ t('rechargeBonus.expires') }} <time :datetime="coupon.expires_at">{{ formatDateTime(coupon.expires_at) }}</time></p>
          </div>
          <button v-if="confirmId !== coupon.id" class="text-sm text-red-600" :disabled="busy" @click="confirmId = coupon.id">{{ t('rechargeBonus.revoke') }}</button>
        </div>
        <div v-if="confirmId === coupon.id" class="mt-3 border-t pt-3 dark:border-dark-700">
          <p class="mb-3 text-sm">{{ t('rechargeBonus.revokeConfirm') }}</p>
          <button class="btn btn-danger mr-2" :disabled="busy" @click="revoke(coupon.id)">{{ t('rechargeBonus.revoke') }}</button>
          <button class="btn btn-secondary" :disabled="busy" @click="confirmId = null">{{ t('common.cancel') }}</button>
        </div>
      </li>
    </ul>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { adminPaymentAPI } from '@/api/admin/payment'
import { useAppStore } from '@/stores/app'
import type { AdminUser } from '@/types'
import type { RechargeCoupon } from '@/types/payment'
import { formatDateTime } from '@/utils/format'

const props = defineProps<{ user: AdminUser }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const { t } = useI18n()
const app = useAppStore()
const coupons = ref<RechargeCoupon[]>([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const confirmId = ref<number | null>(null)
onMounted(async () => {
  try {
    const { data } = await adminPaymentAPI.listUserRechargeCoupons(props.user.id)
    coupons.value = data
  } catch (err) {
    error.value = (err as Error).message || t('common.error')
  } finally {
    loading.value = false
  }
})
async function revoke(id: number) {
  if (busy.value) return
  busy.value = true
  try {
    await adminPaymentAPI.revokeUserRechargeCoupon(props.user.id, id)
    coupons.value = coupons.value.filter(coupon => coupon.id !== id)
    confirmId.value = null
    app.showSuccess(t('rechargeBonus.revoked'))
    emit('changed')
  } catch (err) {
    app.showError((err as Error).message || t('common.error'))
  } finally {
    busy.value = false
  }
}
</script>
