<template>
  <AppLayout>
    <div class="mx-auto max-w-6xl space-y-6 pb-10">
      <div v-if="loading" class="flex items-center justify-center py-24">
        <div class="h-9 w-9 animate-spin rounded-full border-4 border-primary-500 border-t-transparent"></div>
      </div>

      <template v-else>
        <section class="flex items-center justify-between gap-4 rounded-2xl border border-primary-100 bg-gradient-to-r from-white to-primary-50 px-4 py-4 shadow-sm dark:border-dark-700 dark:from-dark-900 dark:to-dark-800 sm:px-6" data-testid="purchase-header">
          <div class="flex min-w-0 items-center gap-3">
            <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-primary-100 text-primary-600 dark:bg-primary-900/40 dark:text-primary-300">
              <Icon :name="activeTab === 'recharge' ? 'creditCard' : 'sparkles'" size="md" />
            </div>
            <div class="min-w-0">
              <h1 class="text-xl font-bold text-gray-900 dark:text-white">
                {{ activeTab === 'recharge' ? t('payment.tabTopUp') : t('payment.tabSubscribe') }}
              </h1>
              <p v-if="user?.username" class="mt-0.5 truncate text-sm text-gray-500 dark:text-gray-400" :title="user.username">
                {{ user.username }}
              </p>
            </div>
          </div>
          <div class="shrink-0 text-right">
            <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('payment.currentBalance') }}</p>
            <p class="mt-0.5 text-xl font-bold tabular-nums text-gray-900 dark:text-white sm:text-2xl">${{ user?.balance?.toFixed(2) || '0.00' }}</p>
          </div>
        </section>

        <!-- Tab Switcher -->
        <div v-if="tabs.length > 1 && paymentPhase === 'select' && !selectedPlan" class="grid grid-cols-2 gap-1 rounded-2xl border border-gray-200/80 bg-gray-100/80 p-1.5 dark:border-dark-700 dark:bg-dark-800/80">
          <button v-for="tab in tabs" :key="tab.key" type="button"
            class="flex items-center justify-center gap-2 rounded-xl px-4 py-3 text-sm font-semibold transition-all"
            :class="activeTab === tab.key ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white' : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="activeTab = tab.key">
            <Icon :name="tab.key === 'recharge' ? 'creditCard' : 'sparkles'" size="sm" />
            {{ tab.label }}
          </button>
        </div>

        <!-- Payment in progress -->
        <template v-if="paymentPhase === 'paying'">
          <PaymentStatusPanel
            :order-id="paymentState.orderId"
            :amount="paymentState.amount"
            :pay-amount="paymentState.payAmount"
            :qr-code="paymentState.qrCode"
            :expires-at="paymentState.expiresAt"
            :payment-type="paymentState.paymentType"
            :pay-url="paymentState.payUrl"
            :order-type="paymentState.orderType"
            :currency="paymentState.currency || selectedCurrency"
            :out-trade-no="paymentState.outTradeNo"
            :mobile-alipay-deep-link="paymentState.alipayMobilePrecreateDeepLink"
            @done="onPaymentDone"
            @success="onPaymentSuccess"
            @settled="onPaymentSettled"
          />
        </template>

        <template v-else>
          <!-- Top-up -->
          <template v-if="activeTab === 'recharge'">
            <div v-if="enabledMethods.length === 0" class="card py-16 text-center">
              <Icon name="creditCard" size="xl" class="mx-auto mb-3 text-gray-300 dark:text-dark-600" />
              <p class="text-gray-500 dark:text-gray-400">{{ t('payment.notAvailable') }}</p>
            </div>
            <div v-else class="grid gap-6 lg:grid-cols-[minmax(0,1.2fr)_minmax(320px,0.8fr)] lg:items-start">
              <section class="card p-6 md:p-8">
                <div class="flex items-start justify-between gap-4">
                  <div>
                    <p class="text-xs font-semibold uppercase tracking-[0.18em] text-primary-500">{{ t('payment.tabTopUp') }}</p>
                    <h2 class="mt-2 text-xl font-bold text-gray-900 dark:text-white">{{ t('payment.quickAmounts') }}</h2>
                    <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('payment.currentBalance') }} · ${{ user?.balance?.toFixed(2) || '0.00' }}</p>
                  </div>
                  <div class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300">
                    <Icon name="creditCard" size="md" />
                  </div>
                </div>
                <div v-if="bonus" class="mt-5 rounded-xl border border-emerald-200 bg-emerald-50 p-4 text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
                  <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
                    <h3 class="font-semibold">{{ t('rechargeBonus.title') }}</h3>
                    <label class="inline-flex cursor-pointer items-center gap-2 text-sm">
                      <input v-model="useCoupon" type="checkbox" class="h-4 w-4 accent-emerald-700" :disabled="submitting" />
                      {{ t('rechargeBonus.apply') }}
                    </label>
                  </div>
                  <fieldset v-if="coupons.length > 1" class="mt-3 grid gap-2 sm:grid-cols-2" :disabled="submitting || !useCoupon">
                    <legend class="sr-only">{{ t('rechargeBonus.choose') }}</legend>
                    <label v-for="coupon in coupons" :key="coupon.id" class="flex items-start gap-2 rounded-lg border p-3 text-sm"
                      :class="useCoupon && bonus.id === coupon.id ? 'border-emerald-600 bg-white dark:bg-emerald-950' : 'border-emerald-200 dark:border-emerald-800'">
                      <input v-model="selectedCouponId" type="radio" name="recharge-coupon" :value="coupon.id" class="mt-1 accent-emerald-700" />
                      <span>
                        {{ t('rechargeBonus.offer', { percent: coupon.percent, n: coupon.remaining_uses }) }}
                        <span class="mt-1 block text-xs">{{ t('rechargeBonus.expires') }} <time :datetime="coupon.expires_at">{{ formatDateTime(coupon.expires_at) }}</time></span>
                      </span>
                    </label>
                  </fieldset>
                  <template v-else>
                    <p class="mt-2 text-sm">{{ t('rechargeBonus.offer', { percent: bonus.percent, n: bonus.remaining_uses }) }}</p>
                    <p class="mt-1 text-xs">{{ t('rechargeBonus.expires') }} <time :datetime="bonus.expires_at">{{ formatDateTime(bonus.expires_at) }}</time></p>
                  </template>
                  <p class="mt-2 text-xs">{{ t('rechargeBonus.confirmBeforeExpiry') }}</p>
                </div>
                <div class="mt-7">
                  <AmountInput
                    v-model="amount"
                    :amounts="[10, 20, 50, 100, 200, 500, 1000, 2000, 5000]"
                    :min="globalMinAmount"
                    :max="globalMaxAmount"
                  />
                  <p v-if="amountError" class="mt-3 rounded-xl bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:bg-amber-900/20 dark:text-amber-300">{{ amountError }}</p>
                </div>
              </section>

              <aside class="card p-6 md:p-7 lg:sticky lg:top-6">
                <div class="flex items-center gap-3">
                  <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-blue-50 text-blue-600 dark:bg-blue-900/30 dark:text-blue-300">
                    <Icon name="creditCard" size="sm" />
                  </div>
                  <div>
                    <h2 class="font-bold text-gray-900 dark:text-white">{{ t('payment.paymentMethod') }}</h2>
                    <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('payment.rechargeAccount') }} · {{ user?.username || '' }}</p>
                  </div>
                </div>
                <div class="mt-5">
                  <PaymentMethodSelector :methods="methodOptions" :selected="selectedMethod" @select="selectedMethod = $event" />
                </div>
                <div v-if="validAmount > 0" class="mt-6 rounded-2xl bg-gray-50 p-4 dark:bg-dark-900/60">
                  <div class="space-y-3 text-sm">
                    <div class="flex justify-between"><span class="text-gray-500 dark:text-gray-400">{{ t('payment.paymentAmount') }}</span><span class="font-medium text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(validAmount) }}</span></div>
                    <div v-if="feeRate > 0" class="flex justify-between"><span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }} ({{ feeRate }}%)</span><span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(feeAmount) }}</span></div>
                    <div v-if="feeRate > 0" class="flex justify-between border-t border-gray-200 pt-3 dark:border-dark-700"><span class="font-semibold text-gray-900 dark:text-white">{{ t('payment.actualPay') }}</span><span class="text-lg font-bold text-primary-600 dark:text-primary-300">{{ formatSelectedPaymentAmount(totalAmount) }}</span></div>
                    <div v-if="useCoupon && bonus" class="flex justify-between text-emerald-700 dark:text-emerald-300"><span>{{ t('rechargeBonus.extra') }}</span><span>+${{ bonusAmount.toFixed(2) }}</span></div>
                    <div v-if="balanceRechargeMultiplier !== 1 || bonus" class="flex justify-between" :class="{ 'border-t border-gray-200 pt-3 dark:border-dark-700': feeRate <= 0 }"><span class="text-gray-500 dark:text-gray-400">{{ t('payment.creditedBalance') }}</span><span class="text-gray-900 dark:text-white">${{ (creditedAmount + bonusAmount).toFixed(2) }}</span></div>
                    <p v-if="balanceRechargeMultiplier !== 1" class="border-t border-gray-200 pt-3 text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400">{{ t('payment.rechargeRatePreview', { usd: balanceRechargeMultiplier.toFixed(2) }) }}</p>
                  </div>
                </div>
                <button :class="['btn mt-5 w-full py-3.5 text-base font-semibold', paymentButtonClass]" :disabled="!canSubmit || submitting" @click="handleSubmitRecharge">
                  <span v-if="submitting" class="flex items-center justify-center gap-2"><span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>{{ t('common.processing') }}</span>
                  <span v-else>{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(totalAmount) }}</span>
                </button>
              </aside>
            </div>
          </template>

          <!-- Subscription -->
          <template v-else-if="activeTab === 'subscription'">
            <template v-if="selectedPlan">
              <div class="grid gap-6 lg:grid-cols-[minmax(0,1.1fr)_minmax(320px,0.9fr)] lg:items-start">
                <section class="selected-checkout-plan-card relative overflow-hidden border border-primary-100 bg-gradient-to-br from-white to-primary-50 p-6 text-gray-900 dark:border-dark-600 dark:from-dark-900 dark:to-primary-950 dark:text-white md:p-8">
                  <div class="relative">
                    <div class="mb-6 flex items-center gap-2 text-sm font-semibold text-primary-700 dark:text-primary-100"><Icon name="sparkles" size="sm" />{{ t('payment.tabSubscribe') }}</div>
                    <h2 class="break-words text-2xl font-bold">{{ selectedPlan.name }}</h2>
                    <div class="mt-4 flex flex-wrap items-baseline gap-2">
                      <span v-if="selectedPlan.original_price" class="text-sm text-gray-500 line-through dark:text-primary-200">{{ formatSelectedSubscriptionPaymentAmount(selectedPlan.original_price) }}</span>
                      <span class="break-all text-4xl font-bold">{{ formatSelectedSubscriptionPaymentAmount(selectedPlan.price) }}</span>
                      <span v-if="selectedPlan.card_mode !== 'deadline'" class="text-sm text-gray-600 dark:text-primary-100">/ {{ planValiditySuffix }}</span>
                    </div>
                    <p v-if="selectedPlan.description" class="mt-4 break-words text-sm leading-6 text-gray-600 dark:text-primary-100">{{ selectedPlan.description }}</p>
                    <SaleCountdown :ends-at="selectedPlan.sale_ends_at" class="mt-4" />
                    <div class="mt-8 grid grid-cols-2 gap-3">
                      <div v-if="selectedPlan.card_mode === 'deadline' && selectedPlan.deadline_at" class="selected-plan-limit col-span-2"><span>{{ t('quotaFeatures.deadline') }}</span><div><time :datetime="selectedPlan.deadline_at">{{ formatDateTimeToMinute(selectedPlan.deadline_at) }}</time></div></div>
                      <div v-if="selectedPlan.total_limit_usd != null" class="selected-plan-limit"><span>{{ t('quotaFeatures.totalLimit') }}</span><div>${{ selectedPlan.total_limit_usd }}</div></div>
                      <div v-if="selectedPlan.daily_limit_usd != null" class="selected-plan-limit"><span>{{ t('payment.planCard.dailyLimit') }}</span><div>${{ selectedPlan.daily_limit_usd }}</div></div>
                      <div v-if="selectedPlan.weekly_limit_usd != null" class="selected-plan-limit"><span>{{ t('payment.planCard.weeklyLimit') }}</span><div>${{ selectedPlan.weekly_limit_usd }}</div></div>
                      <div v-if="selectedPlan.monthly_limit_usd != null" class="selected-plan-limit"><span>{{ t('payment.planCard.monthlyLimit') }}</span><div>${{ selectedPlan.monthly_limit_usd }}</div></div>
                      <div v-if="selectedPlan.total_limit_usd == null && selectedPlan.daily_limit_usd == null && selectedPlan.weekly_limit_usd == null && selectedPlan.monthly_limit_usd == null" class="selected-plan-limit"><span>{{ t('payment.planCard.quota') }}</span><div>{{ t('payment.planCard.unlimited') }}</div></div>
                    </div>
                  </div>
                </section>
                <aside class="card p-6 md:p-7 lg:sticky lg:top-6">
                  <h2 class="text-lg font-bold text-gray-900 dark:text-white">{{ t('payment.paymentMethod') }}</h2>
                  <div class="mt-5" v-if="enabledMethods.length >= 1"><PaymentMethodSelector :methods="subMethodOptions" :selected="selectedMethod" @select="selectedMethod = $event" /></div>
                  <div v-if="feeRate > 0 && selectedPlan.price > 0" class="mt-6 rounded-2xl bg-gray-50 p-4 dark:bg-dark-900/60"><div class="space-y-3 text-sm"><div class="flex justify-between"><span class="text-gray-500 dark:text-gray-400">{{ t('payment.amountLabel') }}</span><span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(subPaymentAmount) }}</span></div><div class="flex justify-between"><span class="text-gray-500 dark:text-gray-400">{{ t('payment.fee') }} ({{ feeRate }}%)</span><span class="text-gray-900 dark:text-white">{{ formatSelectedPaymentAmount(subFeeAmount) }}</span></div><div class="flex justify-between border-t border-gray-200 pt-3 dark:border-dark-700"><span class="font-semibold text-gray-900 dark:text-white">{{ t('payment.actualPay') }}</span><span class="text-lg font-bold text-primary-600 dark:text-primary-300">{{ formatSelectedPaymentAmount(subTotalAmount) }}</span></div></div></div>
                  <button :class="['btn mt-5 w-full py-3.5 text-base font-semibold', paymentButtonClass]" :disabled="!canSubmitSubscription || submitting" @click="confirmSubscribe"><span v-if="submitting" class="flex items-center justify-center gap-2"><span class="h-4 w-4 animate-spin rounded-full border-2 border-white border-t-transparent"></span>{{ t('common.processing') }}</span><span v-else>{{ t('payment.createOrder') }} {{ formatSelectedPaymentAmount(subTotalAmount) }}</span></button>
                  <button class="btn btn-secondary mt-3 w-full" @click="selectedPlan = null">{{ t('common.cancel') }}</button>
                </aside>
              </div>
            </template>
            <template v-else>
              <div class="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
                <h2 class="text-xl font-bold text-gray-900 dark:text-white">{{ t('payment.selectPlan') }}</h2>
                <div class="hidden h-10 w-10 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-300 sm:flex"><Icon name="sparkles" size="sm" /></div>
              </div>
              <div v-if="checkout.plans.length === 0" class="card py-16 text-center"><Icon name="gift" size="xl" class="mx-auto mb-3 text-gray-300 dark:text-dark-600" /><p class="text-gray-500 dark:text-gray-400">{{ t('payment.noPlans') }}</p></div>
              <div v-else :class="planGridClass"><SubscriptionPlanCard v-for="plan in checkout.plans" :key="plan.id" :plan="plan" :active-subscriptions="activeSubscriptions" @select="selectPlan" /></div>
              <div v-if="activeSubscriptions.length > 0" class="card p-5">
                <div class="mb-3 flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white"><Icon name="checkCircle" size="sm" class="text-emerald-500" />{{ t('payment.activeSubscription') }}</div>
                <div class="space-y-2">
                  <div v-for="sub in activeSubscriptions" :key="sub.id" class="flex items-center gap-3 rounded-xl border border-gray-100 bg-gray-50 px-3 py-3 dark:border-dark-700 dark:bg-dark-900/50">
                    <div class="h-8 w-1 shrink-0 rounded-full bg-primary-500"></div>
                    <div class="min-w-0 flex-1">
                      <div class="truncate text-sm font-semibold text-gray-900 dark:text-white">{{ sub.plan?.name || `Plan #${sub.plan_id}` }}</div>
                      <div class="mt-1 flex flex-wrap gap-x-3 text-xs text-gray-400 dark:text-gray-500">
                        <span v-if="sub.plan?.total_limit_usd != null">{{ t('quotaFeatures.totalLimit') }}: ${{ sub.plan.total_limit_usd }}</span>
                        <span v-if="sub.plan?.total_limit_usd == null && sub.plan?.daily_limit_usd == null && sub.plan?.weekly_limit_usd == null && sub.plan?.monthly_limit_usd == null">{{ t('payment.planCard.quota') }}: {{ t('payment.planCard.unlimited') }}</span>
                        <span v-if="sub.is_quota_card">{{ t('quotaFeatures.deadline') }}: <time :datetime="sub.expires_at">{{ formatDateTimeToMinute(sub.expires_at) }}</time></span>
                        <span v-else>{{ t('userSubscriptions.daysRemaining', { days: getDaysRemaining(sub.expires_at) }) }}</span>
                      </div>
                    </div>
                    <span class="badge badge-success shrink-0 text-[10px]">{{ t('userSubscriptions.status.active') }}</span>
                  </div>
                </div>
              </div>
            </template>
          </template>
        </template>

        <div v-if="(checkout.help_text || checkout.help_image_url) && paymentPhase === 'select' && !selectedPlan" class="card overflow-hidden p-5"><div class="flex flex-col items-center gap-4 sm:flex-row"><img v-if="checkout.help_image_url" :src="checkout.help_image_url" alt="" class="h-28 w-full cursor-pointer rounded-xl object-contain sm:w-48" @click="previewImage = checkout.help_image_url" /><p v-if="checkout.help_text" class="flex-1 text-center text-sm leading-6 text-gray-500 dark:text-gray-400 sm:text-left">{{ checkout.help_text }}</p></div></div>
      </template>
    </div>
    <Teleport to="body"><Transition name="modal"><div v-if="previewImage" class="fixed inset-0 z-[60] flex items-center justify-center bg-black/70 p-6 backdrop-blur-sm" @click="previewImage = ''"><img :src="previewImage" alt="" class="max-h-[85vh] max-w-[90vw] rounded-2xl object-contain shadow-2xl" /></div></Transition></Teleport>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { usePaymentStore } from '@/stores/payment'
import { useSubscriptionStore } from '@/stores/subscriptions'
import { useAppStore } from '@/stores'
import { paymentAPI } from '@/api/payment'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import { isMobileDevice } from '@/utils/device'
import type { SubscriptionPlan, CheckoutInfoResponse, CreateOrderResult, OrderType, RechargeCouponChoice } from '@/types/payment'
import AppLayout from '@/components/layout/AppLayout.vue'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector from '@/components/payment/PaymentMethodSelector.vue'
import { METHOD_ORDER, getPaymentPopupFeatures, isBuiltInAlipayMethod, isBuiltInWxpayMethod } from '@/components/payment/providerConfig'
import {
  PAYMENT_RECOVERY_STORAGE_KEY,
  buildCreateOrderPayload,
  clearPaymentRecoverySnapshot,
  decidePaymentLaunch,
  getVisibleMethods,
  normalizeVisibleMethod,
  readPaymentRecoverySnapshot,
  type PaymentRecoverySnapshot,
  writePaymentRecoverySnapshot,
} from '@/components/payment/paymentFlow'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import SaleCountdown from '@/components/payment/SaleCountdown.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import Icon from '@/components/icons/Icon.vue'
import { DEFAULT_PAYMENT_CURRENCY, formatPaymentAmount, normalizePaymentCurrency } from '@/components/payment/currency'
import { planValiditySuffix as validitySuffixOf } from '@/components/payment/validity'
import { formatDateTime, formatDateTimeToMinute } from '@/utils/format'
import type { PaymentMethodOption } from '@/components/payment/PaymentMethodSelector.vue'
import { buildPaymentErrorToastMessage, describePaymentScenarioError } from './paymentUx'
import { hasWechatResumeQuery, parseWechatResumeRoute, stripWechatResumeQuery } from './paymentWechatResume'

const i18n = useI18n()
const { t } = i18n
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const paymentStore = usePaymentStore()
const subscriptionStore = useSubscriptionStore()
const appStore = useAppStore()

const user = computed(() => authStore.user)
const activeSubscriptions = computed(() => subscriptionStore.activeSubscriptions)

function getDaysRemaining(expiresAt: string): number {
  const diff = new Date(expiresAt).getTime() - Date.now()
  return Math.max(0, Math.ceil(diff / (1000 * 60 * 60 * 24)))
}

const loading = ref(true)
const submitting = ref(false)
const errorMessage = ref('')
const errorHintMessage = ref('')
const activeTab = ref<'recharge' | 'subscription'>('recharge')
const amount = ref<number | null>(null)
const selectedMethod = ref('')
const selectedPlan = ref<SubscriptionPlan | null>(null)
const previewImage = ref('')

const paymentPhase = ref<'select' | 'paying'>('select')

interface CreateOrderOptions {
  couponChoice?: RechargeCouponChoice
  openid?: string
  wechatResumeToken?: string
  paymentType?: string
  isResume?: boolean
  mobileQrFallbackAttempted?: boolean
}

interface WeixinJSBridgeLike {
  invoke(
    action: string,
    payload: Record<string, unknown>,
    callback: (result: Record<string, unknown>) => void,
  ): void
}

function emptyPaymentState(): PaymentRecoverySnapshot {
  return {
    orderId: 0,
    amount: 0,
    qrCode: '',
    expiresAt: '',
    paymentType: '',
    payUrl: '',
    outTradeNo: '',
    clientSecret: '',
    intentId: '',
    currency: '',
    countryCode: '',
    paymentEnv: '',
    payAmount: 0,
    orderType: '',
    paymentMode: '',
    resumeToken: '',
    alipayMobilePrecreateDeepLink: false,
    createdAt: 0,
  }
}

function getWeixinJSBridge(): WeixinJSBridgeLike | undefined {
  return (window as Window & { WeixinJSBridge?: WeixinJSBridgeLike }).WeixinJSBridge
}

function waitForWeixinJSBridge(timeoutMs = 4000): Promise<WeixinJSBridgeLike | null> {
  const existing = getWeixinJSBridge()
  if (existing) return Promise.resolve(existing)

  return new Promise((resolve) => {
    let settled = false
    const finish = (bridge: WeixinJSBridgeLike | null) => {
      if (settled) return
      settled = true
      document.removeEventListener('WeixinJSBridgeReady', handleReady)
      document.removeEventListener('onWeixinJSBridgeReady', handleReady)
      window.clearTimeout(timer)
      resolve(bridge)
    }
    const handleReady = () => finish(getWeixinJSBridge() ?? null)
    const timer = window.setTimeout(() => finish(getWeixinJSBridge() ?? null), timeoutMs)
    document.addEventListener('WeixinJSBridgeReady', handleReady, false)
    document.addEventListener('onWeixinJSBridgeReady', handleReady, false)
  })
}

async function invokeWechatJsapiPayment(payload: Record<string, unknown>): Promise<Record<string, unknown>> {
  const bridge = await waitForWeixinJSBridge()
  if (!bridge) {
    throw new Error('WECHAT_JSAPI_UNAVAILABLE')
  }
  return new Promise((resolve) => {
    bridge.invoke('getBrandWCPayRequest', payload, (result) => resolve(result || {}))
  })
}

const paymentState = ref<PaymentRecoverySnapshot>(emptyPaymentState())

function persistRecoverySnapshot(snapshot: PaymentRecoverySnapshot) {
  if (typeof window === 'undefined' || !snapshot.orderId) return
  writePaymentRecoverySnapshot(window.localStorage, snapshot, PAYMENT_RECOVERY_STORAGE_KEY)
}

function removeRecoverySnapshot() {
  if (typeof window === 'undefined') return
  clearPaymentRecoverySnapshot(window.localStorage, PAYMENT_RECOVERY_STORAGE_KEY)
}

function resetPayment() {
  useCoupon.value = true
  paymentPhase.value = 'select'
  paymentState.value = emptyPaymentState()
  removeRecoverySnapshot()
}

async function redirectToPaymentResult(state: PaymentRecoverySnapshot): Promise<void> {
  const query: Record<string, string | undefined> = {}
  if (state.orderId > 0) {
    query.order_id = String(state.orderId)
  }
  if (state.outTradeNo) {
    query.out_trade_no = state.outTradeNo
  }
  if (state.resumeToken) {
    query.resume_token = state.resumeToken
  }
  await router.push({
    path: '/payment/result',
    query,
  })
}

function buildWechatOAuthAuthorizeUrl(
  authorizeUrl: string,
  context: { paymentType: string; orderType: OrderType; planId?: number; orderAmount: number; couponChoice?: RechargeCouponChoice },
): string {
  const normalizedUrl = authorizeUrl.trim()
  if (!normalizedUrl || typeof window === 'undefined') {
    return normalizedUrl
  }

  try {
    const targetUrl = new URL(normalizedUrl, window.location.origin)
    const redirectPath = targetUrl.searchParams.get('redirect') || '/purchase'
    const redirectUrl = new URL(redirectPath, window.location.origin)
    const paymentType = normalizeVisibleMethod(context.paymentType) || context.paymentType.trim() || 'wxpay'

    if (context.couponChoice?.skip_recharge_coupon) {
      redirectUrl.searchParams.set('skip_recharge_coupon', 'true')
    } else if (context.couponChoice?.expected_recharge_bonus_id) {
      redirectUrl.searchParams.set('expected_recharge_bonus_id', String(context.couponChoice.expected_recharge_bonus_id))
    }
    redirectUrl.searchParams.set('payment_type', paymentType)
    redirectUrl.searchParams.set('order_type', context.orderType)

    if (context.planId) {
      redirectUrl.searchParams.set('plan_id', String(context.planId))
    } else {
      redirectUrl.searchParams.delete('plan_id')
    }

    if (context.orderAmount > 0) {
      redirectUrl.searchParams.set('amount', String(context.orderAmount))
    } else {
      redirectUrl.searchParams.delete('amount')
    }

    targetUrl.searchParams.set('redirect', `${redirectUrl.pathname}${redirectUrl.search}`)
    return targetUrl.toString()
  } catch {
    return normalizedUrl
  }
}

function onPaymentDone() {
  const wasSubscription = paymentState.value.orderType === 'subscription'
  resetPayment()
  if (!wasSubscription) void refreshSaleCatalog()
  selectedPlan.value = null
  if (wasSubscription) {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
}

async function onPaymentSuccess() {
  const completedPayment = { ...paymentState.value }
  removeRecoverySnapshot()
  authStore.refreshUser()
  if (paymentState.value.orderType === 'subscription') {
    subscriptionStore.fetchActiveSubscriptions(true).catch(() => {})
  }
  await redirectToPaymentResult(completedPayment)
}

function onPaymentSettled() {
  removeRecoverySnapshot()
}

// All checkout data from single API call
const checkout = ref<CheckoutInfoResponse>({
  methods: {}, global_min: 0, global_max: 0,
  plans: [], balance_disabled: false, balance_recharge_multiplier: 1, subscription_usd_to_cny_rate: 0, recharge_fee_rate: 0, help_text: '', help_image_url: '', stripe_publishable_key: '',
})

const tabs = computed(() => {
  const result: { key: 'recharge' | 'subscription'; label: string }[] = []
  if (!checkout.value.balance_disabled) result.push({ key: 'recharge', label: t('payment.tabTopUp') })
  result.push({ key: 'subscription', label: t('payment.tabSubscribe') })
  return result
})

const visibleMethods = computed(() => getVisibleMethods(checkout.value.methods))
const enabledMethods = computed(() => Object.keys(visibleMethods.value))
const validAmount = computed(() => amount.value ?? 0)
const balanceRechargeMultiplier = computed(() => {
  const multiplier = checkout.value.balance_recharge_multiplier
  return Number.isFinite(multiplier) && multiplier > 0 ? multiplier : 1
})
// 订阅 CNY 换算汇率（1 USD = X CNY）。0 = 未配置，订阅保持 price 直付（与后端 opt-in 条件严格镜像）。
const subscriptionUsdToCnyRate = computed(() => {
  const rate = checkout.value.subscription_usd_to_cny_rate
  return Number.isFinite(rate) && rate > 0 ? rate : 0
})
const clockNow = ref(Date.now())
const useCoupon = ref(true)
const coupons = computed(() => {
  const { recharge_coupons, recharge_bonus } = checkout.value
  const offers = recharge_coupons ?? (recharge_bonus ? [recharge_bonus] : [])
  return offers.filter(coupon => coupon.remaining_uses > 0 && new Date(coupon.expires_at).getTime() > clockNow.value)
})
const selectedCouponId = ref<number | null>(null)
watch(coupons, offers => {
  if (offers.some(coupon => coupon.id === selectedCouponId.value)) return
  if (selectedCouponId.value !== null && useCoupon.value) {
    useCoupon.value = false
    appStore.showError(t('rechargeBonus.changed'))
  }
  selectedCouponId.value = offers[0]?.id ?? null
}, { immediate: true })
const bonus = computed(() => coupons.value.find(coupon => coupon.id === selectedCouponId.value))
const currentCouponChoice = computed<RechargeCouponChoice>(() => useCoupon.value && bonus.value
  ? { expected_recharge_bonus_id: bonus.value.id }
  : { skip_recharge_coupon: true })
const creditedAmount = computed(() => Math.round((validAmount.value * balanceRechargeMultiplier.value) * 100) / 100)
const bonusAmount = computed(() => {
  if (!useCoupon.value || !bonus.value) return 0
  return Math.round(Math.round(creditedAmount.value * 100) * bonus.value.percent / 100) / 100
})

// Adaptive grid: center single card, 2-col for 2 plans, 3-col for 3+
const planGridClass = computed(() => {
  const n = checkout.value.plans.length
  if (n <= 2) return 'grid grid-cols-1 gap-5 sm:grid-cols-2'
  return 'grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-3'
})

// Check if an amount fits a method's [min, max]. 0 = no limit.
function amountFitsMethod(amt: number, methodType: string): boolean {
  if (amt <= 0) return true
  const ml = visibleMethods.value[methodType]
  if (!ml) return false
  if (ml.single_min > 0 && amt < ml.single_min) return false
  if (ml.single_max > 0 && amt > ml.single_max) return false
  return true
}

// Visible methods decide the amount range shown to users.
const globalMinAmount = computed(() => {
  const limits = Object.values(visibleMethods.value)
  if (limits.length === 0) return 0
  if (limits.some(limit => limit.single_min <= 0)) return 0
  return Math.min(...limits.map(limit => limit.single_min))
})
const globalMaxAmount = computed(() => {
  const limits = Object.values(visibleMethods.value)
  if (limits.length === 0) return 0
  if (limits.some(limit => limit.single_max <= 0)) return 0
  return Math.max(...limits.map(limit => limit.single_max))
})

// Selected method's limits (for validation and error messages)
const selectedLimit = computed(() => visibleMethods.value[selectedMethod.value])
const selectedCurrency = computed(() => normalizePaymentCurrency(selectedLimit.value?.currency))
const localeCode = computed(() => {
  const raw = i18n.locale as unknown
  if (typeof raw === 'string') return raw
  if (raw && typeof raw === 'object' && 'value' in raw) {
    return String((raw as { value?: string }).value || '')
  }
  return undefined
})

function currencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function roundPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.round(value * factor) / factor
}

function ceilPaymentAmount(value: number, currency: string): number {
  if (!Number.isFinite(value)) return 0
  const factor = 10 ** currencyFractionDigits(currency)
  return Math.ceil(value * factor) / factor
}

function subscriptionPaymentAmountForCurrency(value: number, currency: string): number {
  const rate = subscriptionUsdToCnyRate.value
  if (rate <= 0 || currency !== DEFAULT_PAYMENT_CURRENCY) return roundPaymentAmount(value, currency)
  return roundPaymentAmount(value * rate, currency)
}

function formatSelectedPaymentAmount(value: number): string {
  return formatPaymentAmount(value, selectedCurrency.value, localeCode.value)
}

function formatSelectedSubscriptionPaymentAmount(value: number): string {
  return formatSelectedPaymentAmount(subscriptionPaymentAmountForCurrency(value, selectedCurrency.value))
}

const methodOptions = computed<PaymentMethodOption[]>(() =>
  enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && amountFitsMethod(validAmount.value, type),
    }
  })
)

const feeRate = computed(() => checkout.value?.recharge_fee_rate ?? 0)
const feeAmount = computed(() =>
  feeRate.value > 0 && validAmount.value > 0
    ? Math.ceil(((validAmount.value * feeRate.value) / 100) * 100) / 100
    : 0
)
const totalAmount = computed(() =>
  feeRate.value > 0 && validAmount.value > 0
    ? Math.round((validAmount.value + feeAmount.value) * 100) / 100
    : validAmount.value
)

const amountError = computed(() => {
  if (validAmount.value <= 0) return ''
  // No method can handle this amount
  if (!enabledMethods.value.some((m) => amountFitsMethod(validAmount.value, m))) {
    return t('payment.amountNoMethod')
  }
  // Selected method can't handle this amount (but others can)
  const ml = selectedLimit.value
  if (ml) {
    if (ml.single_min > 0 && validAmount.value < ml.single_min) return t('payment.amountTooLow', { min: formatSelectedPaymentAmount(ml.single_min) })
    if (ml.single_max > 0 && validAmount.value > ml.single_max) return t('payment.amountTooHigh', { max: formatSelectedPaymentAmount(ml.single_max) })
  }
  return ''
})

const canSubmit = computed(() =>
  validAmount.value > 0
    && amountFitsMethod(validAmount.value, selectedMethod.value)
    && selectedLimit.value?.available !== false
)

const subPaymentAmount = computed(() => {
  const price = selectedPlan.value?.price ?? 0
  return subscriptionPaymentAmountForCurrency(price, selectedCurrency.value)
})

const subFeeAmount = computed(() => {
  if (feeRate.value <= 0 || subPaymentAmount.value <= 0) return 0
  return ceilPaymentAmount((subPaymentAmount.value * feeRate.value) / 100, selectedCurrency.value)
})

const subTotalAmount = computed(() => {
  if (feeRate.value <= 0 || subPaymentAmount.value <= 0) return subPaymentAmount.value
  return roundPaymentAmount(subPaymentAmount.value + subFeeAmount.value, selectedCurrency.value)
})

function subscriptionTotalAmountForCurrency(value: number, currency: string): number {
  const paymentAmount = subscriptionPaymentAmountForCurrency(value, currency)
  if (feeRate.value <= 0 || paymentAmount <= 0) return paymentAmount
  const fee = ceilPaymentAmount((paymentAmount * feeRate.value) / 100, currency)
  return roundPaymentAmount(paymentAmount + fee, currency)
}

// Subscription-specific: method options based on gateway pay amount
const subMethodOptions = computed<PaymentMethodOption[]>(() => {
  const price = selectedPlan.value?.price ?? 0
  return enabledMethods.value.map((type) => {
    const ml = visibleMethods.value[type]
    const currency = normalizePaymentCurrency(ml?.currency)
    return {
      type,
      display_name: ml?.display_name,
      fee_rate: ml?.fee_rate ?? 0,
      available: ml?.available !== false && amountFitsMethod(subscriptionTotalAmountForCurrency(price, currency), type),
    }
  })
})

const canSubmitSubscription = computed(() =>
  selectedPlan.value !== null
    && amountFitsMethod(subTotalAmount.value, selectedMethod.value)
    && selectedLimit.value?.available !== false
)

// Auto-switch to first available method when current selection can't handle the amount
watch(() => [validAmount.value, selectedMethod.value] as const, ([amt, method]) => {
  if (amt <= 0 || amountFitsMethod(amt, method)) return
  const available = enabledMethods.value.find((m) => amountFitsMethod(amt, m))
  if (available) selectedMethod.value = available
})

// Payment button class: follows selected payment method color
const paymentButtonClass = computed(() => {
  const m = selectedMethod.value
  if (!m) return 'btn-primary'
  if (isBuiltInAlipayMethod(m)) return 'btn-alipay'
  if (isBuiltInWxpayMethod(m)) return 'btn-wxpay'
  if (m === 'stripe') return 'btn-stripe'
  if (m === 'airwallex') return 'btn-airwallex'
  return 'btn-primary'
})

const planValiditySuffix = computed(() => {
  if (!selectedPlan.value) return ''
  return validitySuffixOf(selectedPlan.value, t)
})

function selectPlan(plan: SubscriptionPlan) {
  selectedPlan.value = plan
  errorMessage.value = ''
}

async function handleSubmitRecharge() {
  if (!canSubmit.value || submitting.value) return
  await createOrder(validAmount.value, 'balance')
}

async function confirmSubscribe() {
  if (!selectedPlan.value || submitting.value) return
  await createOrder(selectedPlan.value.price, 'subscription', selectedPlan.value.id)
}

async function createOrder(orderAmount: number, orderType: OrderType, planId?: number, options: CreateOrderOptions = {}) {
  submitting.value = true
  errorMessage.value = ''
  errorHintMessage.value = ''
  const requestType = normalizeVisibleMethod(options.paymentType || selectedMethod.value) || options.paymentType || selectedMethod.value
  const couponChoice = orderType === 'balance' ? options.couponChoice ?? currentCouponChoice.value : undefined
  try {
    const payload = buildCreateOrderPayload({
      amount: orderAmount,
      paymentType: requestType,
      orderType,
      planId,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && normalizeVisibleMethod(requestType) === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
    })
    Object.assign(payload, couponChoice)
    if (options.openid) {
      payload.openid = options.openid
    }
    if (options.wechatResumeToken) {
      payload.wechat_resume_token = options.wechatResumeToken
    }

    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const openWindow = (url: string) => {
      const win = window.open(url, 'paymentPopup', getPaymentPopupFeatures())
      if (!win || win.closed) {
        window.location.href = url
      }
    }
    const visibleMethod = normalizeVisibleMethod(requestType) || requestType
    // When user clicks the dedicated Stripe button, leave method blank so the
    // landing page renders Stripe's full Payment Element (card/link/alipay/wxpay).
    const stripeMethod = visibleMethod === 'stripe'
      ? ''
      : visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret && visibleMethod !== 'airwallex'
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod || undefined,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const airwallexRouteUrl = result.client_secret && result.intent_id
      ? router.resolve({
        path: '/payment/airwallex',
        query: {
          order_id: String(result.order_id),
          out_trade_no: result.out_trade_no || undefined,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType,
      isMobile: isMobileDevice(),
      isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
      forceQRCode: !!(checkout.value.alipay_force_qrcode && visibleMethod === 'alipay'),
      mobilePrecreateDeepLink: checkout.value.alipay_mobile_precreate_deep_link === true,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
      airwallexRouteUrl,
    })

    if (decision.kind === 'wechat_oauth' && decision.oauth?.authorize_url) {
      window.location.href = buildWechatOAuthAuthorizeUrl(decision.oauth.authorize_url, {
        paymentType: visibleMethod,
        orderType,
        planId,
        orderAmount,
        couponChoice,
      })
      return
    }

    if (decision.kind === 'unhandled') {
      applyScenarioError({ reason: 'UNHANDLED_PAYMENT_SCENARIO' }, visibleMethod)
      return
    }

    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)

    if (decision.kind === 'stripe_popup') {
      openWindow(decision.paymentState.payUrl)
      return
    }
    if (decision.kind === 'stripe_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'airwallex_route') {
      window.location.href = decision.paymentState.payUrl
      return
    }
    if (decision.kind === 'wechat_jsapi' && decision.jsapi) {
      try {
        const jsapiResult = await invokeWechatJsapiPayment(decision.jsapi as Record<string, unknown>)
        const errMsg = String(jsapiResult.err_msg || '').toLowerCase()
        if (errMsg.includes('cancel')) {
          appStore.showInfo(t('payment.qr.cancelled'))
          resetPayment()
        } else if (errMsg && !errMsg.includes('ok')) {
          resetPayment()
          const fallbackApplied = await attemptMobileQrFallback(
            { reason: 'WECHAT_JSAPI_FAILED', message: errMsg },
            {
              orderAmount,
              orderType,
              planId,
              paymentType: visibleMethod,
              couponChoice,
              attempted: options.mobileQrFallbackAttempted === true,
            },
          )
          if (!fallbackApplied) {
            applyScenarioError({ reason: 'WECHAT_JSAPI_FAILED', message: errMsg }, visibleMethod)
          }
        } else {
          const resultState = { ...decision.paymentState }
          resetPayment()
          await redirectToPaymentResult(resultState)
        }
      } catch (err: unknown) {
        resetPayment()
        const fallbackApplied = await attemptMobileQrFallback(err, {
          orderAmount,
          orderType,
          planId,
          paymentType: visibleMethod,
          couponChoice,
          attempted: options.mobileQrFallbackAttempted === true,
        })
        if (!fallbackApplied) {
          throw err
        }
      }
      return
    }
    if (decision.kind === 'redirect_waiting' && decision.paymentState.payUrl) {
      if (isMobileDevice()) {
        window.location.href = decision.paymentState.payUrl
        return
      }
      openWindow(decision.paymentState.payUrl)
    }
  } catch (err: unknown) {
    const apiErr = err as Record<string, unknown>
    if (apiErr.reason === 'RECHARGE_BONUS_CHANGED') {
      submitting.value = false
      await refreshSaleCatalog()
      appStore.showError(t('rechargeBonus.changed'))
      return
    }
    if (apiErr.reason === 'PLAN_PRICE_CHANGED' || apiErr.reason === 'PLAN_NOT_AVAILABLE') {
      submitting.value = false
      await refreshSaleCatalog()
      appStore.showError(t(`payment.errors.${apiErr.reason}`))
      return
    }
    if (apiErr.reason === 'TOO_MANY_PENDING') {
      const metadata = apiErr.metadata as Record<string, unknown> | undefined
      errorMessage.value = t('payment.errors.tooManyPending', { max: metadata?.max || '' })
      errorHintMessage.value = ''
    } else if (apiErr.reason === 'CANCEL_RATE_LIMITED') {
      errorMessage.value = t('payment.errors.cancelRateLimited')
      errorHintMessage.value = ''
    } else if (await attemptMobileQrFallback(err, {
      orderAmount,
      orderType,
      planId,
      paymentType: requestType,
      couponChoice,
      attempted: options.mobileQrFallbackAttempted === true,
    })) {
      return
    } else {
      const handled = applyScenarioError(
        err,
        normalizeVisibleMethod(options.paymentType || selectedMethod.value) || selectedMethod.value,
      )
      if (!handled) {
        errorMessage.value = extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('payment.result.failed')))
        errorHintMessage.value = ''
      }
      if (handled) {
        return
      }
    }
    appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  } finally {
    submitting.value = false
  }
}

interface MobileQrFallbackContext {
  couponChoice?: RechargeCouponChoice
  orderAmount: number
  orderType: OrderType
  planId?: number
  paymentType: string
  attempted: boolean
}

function shouldFallbackToDesktopQr(err: unknown, paymentMethod: string, attempted: boolean): boolean {
  if (attempted || !isMobileDevice()) {
    return false
  }

  const normalizedMethod = normalizeVisibleMethod(paymentMethod) || paymentMethod
  const reason = typeof err === 'object' && err && 'reason' in err && typeof err.reason === 'string'
    ? err.reason
    : ''
  const message = err instanceof Error
    ? err.message
    : (typeof err === 'object' && err && 'message' in err && typeof err.message === 'string'
      ? err.message
      : '')
  const normalizedMessage = message.toLowerCase()

  if (normalizedMethod === 'wxpay') {
    return reason === 'WECHAT_H5_NOT_AUTHORIZED'
      || reason === 'WECHAT_PAYMENT_MP_NOT_CONFIGURED'
      || reason === 'WECHAT_JSAPI_FAILED'
      || reason === 'PAYMENT_GATEWAY_ERROR'
      || reason === 'UNHANDLED_PAYMENT_SCENARIO'
      || normalizedMessage.includes('weixinjsbridge is unavailable')
      || normalizedMessage.includes('wechat_jsapi_unavailable')
  }

  if (normalizedMethod === 'alipay') {
    return reason === 'PAYMENT_GATEWAY_ERROR' || reason === 'UNHANDLED_PAYMENT_SCENARIO'
  }

  return false
}

async function attemptMobileQrFallback(err: unknown, context: MobileQrFallbackContext): Promise<boolean> {
  if (!shouldFallbackToDesktopQr(err, context.paymentType, context.attempted)) {
    return false
  }

  try {
    const visibleMethod = normalizeVisibleMethod(context.paymentType) || context.paymentType
    const payload = buildCreateOrderPayload({
      amount: context.orderAmount,
      paymentType: visibleMethod,
      orderType: context.orderType,
      planId: context.planId,
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isMobile: false,
      isWechatBrowser: false,
    })
    Object.assign(payload, context.couponChoice)
    const result = await paymentStore.createOrder(payload) as CreateOrderResult & { resume_token?: string }
    const stripeMethod = visibleMethod === 'wxpay' ? 'wechat_pay' : 'alipay'
    const stripeRouteUrl = result.client_secret
      ? router.resolve({
        path: '/payment/stripe',
        query: {
          order_id: String(result.order_id),
          method: stripeMethod,
          resume_token: result.resume_token || undefined,
        },
      }).href
      : ''
    const decision = decidePaymentLaunch(result, {
      visibleMethod,
      orderType: context.orderType,
      isMobile: false,
      isWechatBrowser: false,
      stripePopupUrl: stripeRouteUrl,
      stripeRouteUrl,
    })

    if (decision.kind !== 'qr_waiting' || !decision.paymentState.qrCode) {
      return false
    }

    errorMessage.value = ''
    errorHintMessage.value = ''
    paymentState.value = decision.paymentState
    paymentPhase.value = 'paying'
    persistRecoverySnapshot(decision.recovery)
    appStore.showWarning(t('payment.errors.mobilePaymentFallbackToQr'))
    return true
  } catch {
    return false
  }
}

function applyScenarioError(err: unknown, paymentMethod: string): boolean {
  const descriptor = describePaymentScenarioError(err, {
    paymentMethod,
    isMobile: isMobileDevice(),
    isWechatBrowser: typeof window !== 'undefined' && /MicroMessenger/i.test(window.navigator.userAgent),
  })
  if (!descriptor) {
    errorMessage.value = ''
    errorHintMessage.value = ''
    return false
  }
  errorMessage.value = t(descriptor.messageKey)
  errorHintMessage.value = descriptor.hintKey ? t(descriptor.hintKey) : ''
  appStore.showError(buildPaymentErrorToastMessage(errorMessage.value, errorHintMessage.value))
  return true
}

async function resumeWechatPaymentFromQuery() {
  const resume = parseWechatResumeRoute(route.query, checkout.value.plans, validAmount.value)
  if (!resume) {
    return
  }

  if (resume.couponChoice) useCoupon.value = !resume.couponChoice.skip_recharge_coupon
  selectedMethod.value = resume.paymentType
  if (resume.orderType === 'balance' && resume.orderAmount > 0) {
    amount.value = resume.orderAmount
  }
  if (resume.orderType === 'subscription' && resume.planId) {
    selectedPlan.value = checkout.value.plans.find(plan => plan.id === resume.planId) ?? null
  }

  await router.replace({ path: route.path, query: stripWechatResumeQuery(route.query) })

  if (resume.wechatResumeToken) {
    await createOrder(0, resume.orderType, resume.planId, {
      wechatResumeToken: resume.wechatResumeToken,
      paymentType: resume.paymentType,
      isResume: true,
      couponChoice: resume.couponChoice,
    })
    return
  }

  if (resume.orderAmount > 0 && resume.openid) {
    await createOrder(resume.orderAmount, resume.orderType, resume.planId, {
      openid: resume.openid,
      paymentType: resume.paymentType,
      isResume: true,
      couponChoice: resume.couponChoice,
    })
  }
}

let saleTimer: ReturnType<typeof setInterval> | undefined
let saleDisposed = false
let saleRefreshPending = false
let lastSaleRefresh = Date.now()
async function refreshSaleCatalog() {
  if (saleDisposed || saleRefreshPending || submitting.value || loading.value || paymentPhase.value !== 'select') return
  saleRefreshPending = true
  try {
    const { data } = await paymentAPI.getCheckoutInfo()
    if (saleDisposed) return
    checkout.value = data
    if (selectedPlan.value) {
      const previous = selectedPlan.value
      selectedPlan.value = data.plans.find(plan => plan.id === previous.id) ?? null
      if (!selectedPlan.value) appStore.showError(t('quotaFeatures.offSale'))
      else if (selectedPlan.value.price !== previous.price) appStore.showError(t('quotaFeatures.priceChanged'))
    }
  } catch { /* Keep the last catalog on transient network failures; orders are validated server-side. */ }
  finally { saleRefreshPending = false; lastSaleRefresh = Date.now() }
}
onBeforeUnmount(() => { saleDisposed = true; if (saleTimer) clearInterval(saleTimer) })
onMounted(async () => {
  try {
    const res = await paymentAPI.getCheckoutInfo()
    checkout.value = res.data
    if (enabledMethods.value.length) {
      const order: readonly string[] = METHOD_ORDER
      const sorted = [...enabledMethods.value].sort((a, b) => {
        const ai = order.indexOf(a)
        const bi = order.indexOf(b)
        return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi)
      })
      selectedMethod.value = sorted[0]
    }
    if (typeof window !== 'undefined') {
      if (hasWechatResumeQuery(route.query)) {
        removeRecoverySnapshot()
      }
      const routeResumeToken = typeof route.query.resume_token === 'string'
        ? route.query.resume_token
        : typeof route.query.wechat_resume_token === 'string'
          ? route.query.wechat_resume_token
          : undefined
      const restored = readPaymentRecoverySnapshot(
        window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY),
        { resumeToken: routeResumeToken },
      )
      if (restored) {
        paymentState.value = restored
        paymentPhase.value = 'paying'
        const restoredMethod = normalizeVisibleMethod(restored.paymentType)
          || (visibleMethods.value[restored.paymentType] ? restored.paymentType : '')
        if (restoredMethod) {
          selectedMethod.value = restoredMethod
        }
      } else {
        removeRecoverySnapshot()
      }
    }
    await resumeWechatPaymentFromQuery()
    if (checkout.value.balance_disabled) {
      activeTab.value = 'subscription'
    }
    // Handle renewal navigation: ?tab=subscription&plan=123
    if (route.query.tab === 'subscription') {
      activeTab.value = 'subscription'
      if (route.query.plan) {
        const planId = Number(route.query.plan)
        selectedPlan.value = checkout.value.plans.find(p => p.id === planId) ?? null
      }
    }
  } catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
  finally { loading.value = false }
  // Fetch active subscriptions (uses cache, non-blocking)
  subscriptionStore.fetchActiveSubscriptions().catch(() => {})
  if (saleDisposed) return
  lastSaleRefresh = Date.now()
  saleTimer = setInterval(() => {
    const now = Date.now()
    clockNow.value = now
    const bonusEnd = checkout.value.recharge_bonus?.expires_at
    const bonusExpired = bonusEnd && new Date(bonusEnd).getTime() <= now && new Date(bonusEnd).getTime() > lastSaleRefresh
    const boundaryReached = bonusExpired || checkout.value.plans.some(plan =>
      (plan.sale_ends_at && new Date(plan.sale_ends_at).getTime() <= now && new Date(plan.sale_ends_at).getTime() > lastSaleRefresh) ||
      plan.sale_schedule?.price_steps?.some(step => new Date(step.at).getTime() > lastSaleRefresh && new Date(step.at).getTime() <= now))
    if (boundaryReached || now - lastSaleRefresh >= 30000) void refreshSaleCatalog()
  }, 1000)
})
</script>

<style scoped>
.selected-checkout-plan-card {
  isolation: isolate;
  border-radius: 22px;
  @apply shadow-sm;
}

.selected-plan-limit {
  @apply min-w-0 rounded-2xl border border-primary-100 bg-white/70 p-3 dark:border-white/15 dark:bg-white/10;
}

.selected-plan-limit > span {
  @apply text-xs text-gray-600 dark:text-primary-100;
}

.selected-plan-limit > div {
  @apply mt-1 break-words font-semibold;
}

.selected-checkout-plan-card::before {
  content: '';
  position: absolute;
  top: 0;
  right: 24px;
  left: 24px;
  height: 1px;
  background: linear-gradient(90deg, transparent, #7aa5ff, #6be4ea, transparent);
}

.selected-checkout-plan-card > .relative {
  position: relative;
  z-index: 1;
}

.selected-checkout-plan-card > .pointer-events-none {
  position: absolute;
  z-index: 0;
}
</style>
