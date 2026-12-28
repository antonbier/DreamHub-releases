<!--
  AI Center → Assistant: a proposal the assistant just made, as a card inside
  the conversation (docs/archive/assistant/UX_PLAN.md, U3). The proposals store on the
  box is the one source of truth: the card looks the proposal up in the open
  list its parent holds and acts on it with the same calls the Inbox uses
  (POST /proposals/{id}/open → a fresh preview, then POST /plans/{id}/apply;
  DELETE to discard), so nothing here changes anything without the person's
  click on the preview (PRINCIPLES.md, "Preview and confirm"). A rule is the
  one exception to "apply here": its confirmation (the dry run beside the
  sentence) lives in the Inbox, so the card links there. The reason and every
  value in a preview are text from the model or the box: plain text.
-->
<template>
  <section class="rounded-sm border border-line-soft bg-bg p-3" :aria-label="label" data-test="proposal-card">
    <p class="text-[12px] text-faint">{{ t(isRule ? 'ask.card.ruleEyebrow' : 'ask.card.eyebrow') }}</p>
    <p class="mt-0.5 text-[14px] font-semibold text-text">{{ label }}</p>

    <p v-if="!proposal && !unknown" class="mt-1 text-[13px] text-muted" data-test="card-settled">{{ t('ask.card.settled') }}</p>
    <template v-else>
      <p v-if="proposal?.reason" class="mt-1 text-[13px] text-muted">{{ t('proposals.reason') }}: <q>{{ proposal.reason }}</q></p>

      <PlanPreview
        v-if="plan"
        class="mt-2"
        :plan="plan"
        :confirm-label="t('proposals.apply')"
        :busy="busy"
        :error="applyError"
        :danger="danger"
        @confirm="apply"
        @cancel="plan = null"
      >
        <ul class="flex flex-col gap-1.5">
          <li v-for="(c, i) in plan.changes" :key="i">
            <span class="font-semibold">{{ te(`proposals.change.${c.type}`) ? t(`proposals.change.${c.type}`) : c.type }}</span>
            <dl class="mt-0.5 grid grid-cols-[max-content_1fr] gap-x-3 text-[12.5px]">
              <template v-for="row in rows(c)" :key="row.key">
                <dt class="text-muted">{{ row.key }}</dt>
                <dd class="min-w-0 break-words text-text">{{ row.value }}</dd>
              </template>
            </dl>
          </li>
        </ul>
      </PlanPreview>
      <p v-else-if="problem" class="mt-2 text-[13px] text-warn" role="alert">{{ problem }}</p>

      <form v-if="needPin" class="mt-2 flex flex-wrap items-center gap-2" @submit.prevent="review(pin)">
        <label class="text-[13px] text-text" :for="`card-pin-${id}`">{{ t('proposals.pin') }}</label>
        <input :id="`card-pin-${id}`" v-model="pin" type="password" inputmode="numeric" autocomplete="off" class="w-32 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
        <button type="submit" class="btn-primary" :disabled="!pin || busy">{{ t('proposals.review') }}</button>
      </form>
      <p v-if="error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ error }}</p>

      <div v-if="!plan && !needPin" class="mt-3 flex flex-wrap items-center gap-3">
        <RouterLink
          v-if="isRule"
          :to="{ path: '/discovery', query: { tab: 'inbox' } }"
          class="btn-primary"
          data-test="card-open-inbox"
          @click="emit('openInbox')"
        >
          {{ t('ask.card.reviewRule') }}
        </RouterLink>
        <button v-else type="button" class="btn-primary" :disabled="busy" data-test="card-review" @click="review()">{{ t('proposals.review') }}</button>
        <button
          type="button"
          class="text-[12.5px]"
          :class="confirming ? 'text-warn' : 'text-accent hover:underline'"
          data-test="card-discard"
          @click="discard"
        >
          {{ confirming ? t('proposals.confirmDiscard') : t('proposals.discard') }}
        </button>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { usePlanError } from '@/composables/usePlanError'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import { planRows } from '@/lib/planRows'
import type { Plan, PlanChange, Proposal } from '@/api/types'

const props = defineProps<{
  id: number
  capability: string
  title: string
  // The proposal from the open list; undefined once it was applied, discarded or has expired.
  proposal?: Proposal
  // The open list could not be read: the proposal may well be open, so do not call it settled.
  unknown?: boolean
}>()
const emit = defineEmits<{ changed: []; openInbox: [] }>()

const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { friendly } = useFriendlyError()
const { planErrorMessage } = usePlanError()

const plan = ref<Plan | null>(null)
const problem = ref('')
const error = ref('')
const applyError = ref('')
const busy = ref(false)
const needPin = ref(false)
const pin = ref('')
const confirming = ref(false)

const isRule = computed(() => props.capability === 'rule')
const danger = computed(() => props.capability === 'timer.delete' || props.capability === 'recordings.trash')
const label = computed(() => (te(`proposals.capability.${props.capability}`) ? t(`proposals.capability.${props.capability}`) : props.title))

function rows(c: PlanChange): { key: string; value: string }[] {
  return planRows(
    c,
    (at) => formatMoment(at * 1000, 'dateTime', locale.value, timeZone.value),
    (key) => (te(`proposals.field.${key}`) ? t(`proposals.field.${key}`) : key),
    (on) => t(on ? 'proposals.yes' : 'proposals.no'),
  )
}

async function review(withPin?: string) {
  busy.value = true
  error.value = ''
  problem.value = ''
  try {
    const rev = await api.proposals.open(props.id, withPin)
    if (rev.problem) {
      problem.value = te(`proposals.problem.${rev.problem.code}`) ? t(`proposals.problem.${rev.problem.code}`) : rev.problem.message
    } else {
      plan.value = rev.plan
    }
    needPin.value = false
    pin.value = ''
  } catch (err) {
    if (err instanceof ApiError && (err.code === 'pin_required' || err.code === 'pin_wrong')) {
      needPin.value = true
      pin.value = ''
      error.value = err.code === 'pin_wrong' ? t('proposals.pinWrong') : t('proposals.pinNeeded')
    } else {
      error.value = err instanceof ApiError && te(`proposals.error.${err.code}`) ? t(`proposals.error.${err.code}`) : planErrorMessage(err)
    }
  } finally {
    busy.value = false
  }
}

async function apply() {
  if (!plan.value) return
  busy.value = true
  applyError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    emit('changed')
  } catch (err) {
    applyError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function discard() {
  if (!confirming.value) {
    confirming.value = true
    return
  }
  confirming.value = false
  try {
    await api.proposals.discard(props.id)
    plan.value = null
    emit('changed')
  } catch (err) {
    error.value = friendly(err).text
  }
}
</script>
