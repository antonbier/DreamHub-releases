<!--
  AI Center → Inbox (docs/assistant/MCP_PLAN.md, "Proposals tab";
  UX_PLAN.md, U2): every proposal, wherever it came from (the built-in
  assistant, an external one over MCP, a rule), filterable by origin. A proposal is a saved call, not a plan, so
  "Review" asks the box for a fresh preview (POST /proposals/{id}/open) and
  only the person's "Apply" changes anything (PRINCIPLES.md, "Preview and
  confirm"). The assistant's reason and every value in the preview are
  text from outside: shown as plain text, never as markup.
-->
<template>
  <div class="mt-5">
    <p class="rounded-sm border border-line-soft bg-tile px-3 py-2 text-[13.5px] text-muted">{{ t('proposals.intro') }}</p>
    <p v-if="done" ref="doneEl" tabindex="-1" class="mt-4 text-[13.5px] text-text outline-none" role="status" data-test="done">
      {{ done }}
      <RouterLink v-if="doneTo" :to="doneTo.to" class="ms-2 text-accent hover:underline" data-test="done-link">{{ doneTo.label }}</RouterLink>
    </p>
    <p v-if="loading" class="mt-4 text-[13px] text-muted">{{ t('common.loading') }}</p>
    <LoadError v-else-if="error && proposals.length === 0" :message="error" @retry="load" />
    <div v-else-if="proposals.length === 0" class="mt-5 flex flex-col items-center gap-3 rounded-sm border border-dashed border-line px-6 py-10 text-center">
      <Icon name="recommendations" :size="28" class="text-faint" />
      <p class="max-w-md text-[14px] text-muted">{{ t('proposals.empty') }}</p>
    </div>
    <template v-else>
    <div class="mt-4 flex flex-wrap gap-2" role="group" :aria-label="t('proposals.filter.label')" data-test="filter">
      <button
        v-for="f in filters"
        :key="f.id"
        type="button"
        class="rounded-full border px-3 py-1 text-[13px]"
        :class="filter === f.id ? 'border-accent bg-accent/15 text-text' : 'border-line text-muted hover:bg-tile-2'"
        :aria-pressed="filter === f.id"
        @click="filter = f.id"
      >
        {{ f.label }} ({{ f.count }})
      </button>
    </div>
    <ul class="mt-4 flex flex-col gap-3">
      <li v-for="p in shown" :key="p.id" data-test="proposal" class="rounded-sm border border-line bg-tile p-4">
        <div class="flex flex-wrap items-baseline gap-x-2">
          <span class="text-[14.5px] font-semibold text-text">{{ capabilityLabel(p.capability) }}<template v-if="subject(p)"> · <span data-test="subject">{{ subject(p) }}</span></template></span>
          <span class="text-[12.5px] text-faint">{{ originText(p) }} · {{ formatDate(p.createdAt) }}</span>
        </div>
        <p v-if="p.reason" class="mt-1.5 text-[13px] text-muted [overflow-wrap:anywhere]" data-test="reason">{{ t('proposals.reason') }}: <q>{{ p.reason }}</q></p>
        <p class="mt-1 text-[12px] text-faint">{{ t('proposals.expires', { when: formatDate(p.expiresAt) }) }}</p>

        <div v-if="review[p.id]" class="mt-3">
          <div v-if="review[p.id].problem" class="flex flex-col items-start gap-2">
            <p class="text-[13px] text-warn" role="alert">{{ problemText(review[p.id].problem!) }}</p>
            <!-- A problem that may pass (the hub is not there right now) can be looked at again; the proposal stays (F-042). -->
            <button v-if="review[p.id].problem!.code === 'unavailable'" type="button" class="btn-primary" :disabled="busy === p.id" data-test="review-retry" @click="retry(p)">
              {{ busy === p.id ? t('common.loading') : t('proposals.retry') }}
            </button>
            <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="busy === p.id" @click="close(p.id)">{{ t('plan.cancel') }}</button>
          </div>
          <!-- A rule an assistant wrote: the same confirmation as the rule editor's second step. -->
          <section v-else-if="review[p.id].rule" class="flex flex-col gap-3" :aria-label="t('proposals.capability.rule')" data-test="rule-review">
            <p class="text-[13px] text-muted">{{ t('proposals.rule.intro') }}</p>
            <RuleConfirmation :rule="review[p.id].rule!" :catalog="ruleCatalog" :dry="review[p.id].dryRun ?? null" />
            <p v-if="applyError[p.id]" class="text-[13px] text-warn" role="alert">{{ applyError[p.id] }}</p>
            <div class="flex flex-wrap gap-3">
              <button type="button" class="btn-primary" :disabled="busy === p.id || !!review[p.id].dryRun?.invalid?.length" @click="confirmRule(p)">
                {{ busy === p.id ? t('common.loading') : t('proposals.rule.confirm') }}
              </button>
              <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="busy === p.id" @click="close(p.id)">{{ t('plan.cancel') }}</button>
            </div>
          </section>
          <PlanPreview
            v-else-if="review[p.id].plan"
            :plan="review[p.id].plan!"
            :confirm-label="t('proposals.apply')"
            :busy="busy === p.id"
            :error="applyError[p.id]"
            :danger="isDanger(p.capability)"
            @confirm="apply(p)"
            @cancel="close(p.id)"
          >
            <ul class="flex flex-col gap-1.5">
              <li v-for="(c, i) in review[p.id].plan!.changes" :key="i">
                <span class="font-semibold">{{ changeLabel(c.type) }}</span>
                <dl class="mt-0.5 grid grid-cols-[max-content_1fr] gap-x-3 text-[12.5px]">
                  <template v-for="row in rows(c)" :key="row.key">
                    <dt class="text-muted">{{ row.key }}</dt>
                    <dd class="min-w-0 break-words text-text">{{ row.value }}</dd>
                  </template>
                </dl>
              </li>
            </ul>
          </PlanPreview>
        </div>

        <form v-if="pinFor === p.id" class="mt-3 flex flex-wrap items-center gap-2" @submit.prevent="open(p, pin)">
          <label class="text-[13px] text-text" :for="`pin-${p.id}`">{{ t('proposals.pin') }}</label>
          <input :id="`pin-${p.id}`" v-model="pin" type="password" inputmode="numeric" autocomplete="off" class="w-32 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
          <button type="submit" class="btn-primary" :disabled="!pin || busy === p.id">{{ t('proposals.review') }}</button>
        </form>
        <p v-if="rowError[p.id]" class="mt-2 text-[12.5px] text-warn" role="alert">{{ rowError[p.id] }}</p>

        <div v-if="!review[p.id] && pinFor !== p.id" class="mt-3 flex gap-3">
          <button type="button" class="btn-primary" :disabled="busy === p.id" :aria-label="t('proposals.reviewFor', { name: subject(p) || capabilityLabel(p.capability) })" @click="open(p)">{{ t('proposals.review') }}</button>
        </div>
        <button
          type="button"
          class="mt-3 text-[12.5px]"
          :class="confirmingId === p.id ? 'text-warn' : 'text-accent hover:underline'"
          :aria-label="(confirmingId === p.id ? t('proposals.confirmDiscard') : t('proposals.discard')) + ': ' + (subject(p) || capabilityLabel(p.capability))"
          @click="discard(p.id)"
        >
          {{ confirmingId === p.id ? t('proposals.confirmDiscard') : t('proposals.discard') }}
        </button>
      </li>
    </ul>
    <p class="mt-4 text-[12.5px] text-faint">{{ t('proposals.expiryNote') }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import LoadError from '@/components/LoadError.vue'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import RuleConfirmation from '@/components/automation/RuleConfirmation.vue'
import { formatMoment } from '@/lib/format'
import { planRows } from '@/lib/planRows'
import { useProposalsStore } from '@/stores/proposals'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { usePlanError } from '@/composables/usePlanError'
import type { PlanChange, Proposal, ProposalReview, RuleCapability } from '@/api/types'

const { t, te, locale } = useI18n()
const { friendly } = useFriendlyError()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()

const emit = defineEmits<{ changed: [count: number] }>()

const proposalsStore = useProposalsStore()
const proposals = ref<Proposal[]>([])
type Origin = 'assistant' | 'external' | 'rule'
type Filter = 'all' | Origin
const filter = ref<Filter>('all')
const loading = ref(true)
const error = ref('')
const review = reactive<Record<number, ProposalReview>>({})
const rowError = reactive<Record<number, string>>({})
const applyError = reactive<Record<number, string>>({})
const busy = ref<number | null>(null)
const pinFor = ref<number | null>(null)
const pin = ref('')
const confirmingId = ref<number | null>(null)
// What the last apply or confirmation did, so the card leaving the list is not the only sign.
const done = ref('')
// Where the change can be seen, when there is a page for it (a timer: the timer list).
const doneTo = ref<{ to: string; label: string } | null>(null)
const doneEl = ref<HTMLElement | null>(null)
// The card that was just applied leaves the list and takes the keyboard focus
// with it: say what happened where the person is, and put the focus there.
async function announceDone(text: string) {
  done.value = text
  await nextTick()
  doneEl.value?.focus()
  doneEl.value?.scrollIntoView?.({ block: 'nearest' })
}
// Names of the rules whose proposals are listed (origin "rule:<id>").
const ruleNames = reactive<Record<string, string>>({})
// The capability catalog, fetched when the first rule proposal is opened:
// the rule's sentence needs the titles.
const ruleCatalog = ref<RuleCapability[]>([])

function formatDate(iso: string): string {
  return formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)
}
function capabilityLabel(id: string): string {
  return te(`proposals.capability.${id}`) ? t(`proposals.capability.${id}`) : id
}
// What a proposal is about, from its input, so a column of "Create a timer"
// cards can be told apart before one is opened. Plain text, whatever the
// proposer wrote.
function subject(p: Proposal): string {
  const i = p.input ?? {}
  for (const k of ['name', 'title', 'eventTitle']) {
    const v = i[k]
    if (typeof v === 'string' && v.trim() !== '') return v.trim().slice(0, 80)
  }
  if (typeof i.path === 'string' && i.path !== '') return i.path.split('/').filter(Boolean).pop()?.slice(0, 80) ?? ''
  return ''
}
function changeLabel(type: string): string {
  return te(`proposals.change.${type}`) ? t(`proposals.change.${type}`) : type
}
// Who made a proposal: an assistant token by its name, a rule by the rule's
// name (RULES_PLAN.md, R5).
// The built-in assistant's token has a fixed name (agent.TokenName); the
// label is a convenience, not a permission.
const BUILT_IN = 'Ask assistant'
function originKind(p: Proposal): Origin {
  if (p.origin.startsWith('rule:')) return 'rule'
  return p.origin === BUILT_IN ? 'assistant' : 'external'
}
function originText(p: Proposal): string {
  switch (originKind(p)) {
    case 'rule':
      return t('proposals.fromRule', { name: ruleNames[p.origin] ?? t('proposals.aRule') })
    case 'assistant':
      return t('proposals.fromAssistant')
    default:
      return t('proposals.fromExternal', { origin: p.origin })
  }
}
const filters = computed(() => {
  const n = (k: Origin) => proposals.value.filter((p) => originKind(p) === k).length
  return [
    { id: 'all' as Filter, label: t('proposals.filter.all'), count: proposals.value.length },
    { id: 'assistant' as Filter, label: t('proposals.filter.assistant'), count: n('assistant') },
    { id: 'external' as Filter, label: t('proposals.filter.external'), count: n('external') },
    { id: 'rule' as Filter, label: t('proposals.filter.automations'), count: n('rule') },
  ]
})
const shown = computed(() => (filter.value === 'all' ? proposals.value : proposals.value.filter((p) => originKind(p) === filter.value)))
async function loadRuleNames() {
  if (!proposals.value.some((p) => p.origin.startsWith('rule:'))) return
  try {
    for (const r of (await api.rules.list()).rules) ruleNames[`rule:${r.id}`] = r.rule.name
  } catch {
    // A profile that may not see rules just gets "a rule".
  }
}
function isDanger(id: string): boolean {
  return id === 'timer.delete' || id === 'recordings.trash'
}
// A call that no longer fits (the timer is gone, the box is off) is the
// person's information, not an error of theirs.
function problemText(p: { code: string; message: string }): string {
  return te(`proposals.problem.${p.code}`) ? t(`proposals.problem.${p.code}`) : p.message
}

function rows(c: PlanChange): { key: string; value: string }[] {
  return planRows(
    c,
    (at) => formatMoment(at * 1000, 'dateTime', locale.value, timeZone.value),
    (key) => (te(`proposals.field.${key}`) ? t(`proposals.field.${key}`) : key),
    (on) => t(on ? 'proposals.yes' : 'proposals.no'),
  )
}

async function load() {
  // Only the first read hides the list; a reload after a change keeps it.
  loading.value = proposals.value.length === 0
  try {
    proposals.value = (await api.proposals.list()).proposals
    error.value = ''
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    loading.value = false
  }
  // A filter whose last proposal is gone would show an empty list.
  if (filter.value !== 'all' && !proposals.value.some((p) => originKind(p) === filter.value)) filter.value = 'all'
  proposalsStore.set(proposals.value.length)
  emit('changed', proposals.value.length)
  await loadRuleNames()
}

async function open(p: Proposal, withPin?: string) {
  busy.value = p.id
  rowError[p.id] = ''
  done.value = ''
  try {
    const rev = await api.proposals.open(p.id, withPin)
    if (rev.rule && ruleCatalog.value.length === 0) ruleCatalog.value = (await api.rules.catalog()).capabilities
    review[p.id] = rev
    pinFor.value = null
    pin.value = ''
  } catch (err) {
    if (err instanceof ApiError && (err.code === 'pin_required' || err.code === 'pin_wrong')) {
      pinFor.value = p.id
      pin.value = ''
      rowError[p.id] = err.code === 'pin_wrong' ? t('proposals.pinWrong') : t('proposals.pinNeeded')
    } else {
      rowError[p.id] = err instanceof ApiError && te(`proposals.error.${err.code}`) ? t(`proposals.error.${err.code}`) : planErrorMessage(err)
    }
  } finally {
    busy.value = null
  }
}

// Ask for a fresh preview of a proposal whose review ran into a passing problem.
async function retry(p: Proposal) {
  delete review[p.id]
  await open(p)
}

function close(id: number) {
  delete review[id]
  applyError[id] = ''
}

async function apply(p: Proposal) {
  const plan = review[p.id]?.plan
  if (!plan) return
  busy.value = p.id
  applyError[p.id] = ''
  try {
    await api.plans.apply(plan.id)
    delete review[p.id]
    await load()
    doneTo.value = p.capability.startsWith('timer.') ? { to: '/timers', label: t('proposals.doneTimers') } : null
    await announceDone(t('proposals.done'))
  } catch (err) {
    applyError[p.id] = planErrorMessage(err)
  } finally {
    busy.value = null
  }
}

// The person's confirmation of a rule proposal: the server validates the
// rule again and creates it; until now it did not exist.
async function confirmRule(p: Proposal) {
  busy.value = p.id
  applyError[p.id] = ''
  try {
    await api.proposals.confirmRule(p.id)
    delete review[p.id]
    await load()
    doneTo.value = null
    await announceDone(t('proposals.rule.created'))
  } catch (err) {
    applyError[p.id] = err instanceof ApiError && te(`proposals.error.${err.code}`) ? t(`proposals.error.${err.code}`) : friendly(err).text
  } finally {
    busy.value = null
  }
}

async function discard(id: number) {
  if (confirmingId.value !== id) {
    confirmingId.value = id
    return
  }
  confirmingId.value = null
  try {
    await api.proposals.discard(id)
    delete review[id]
    await load()
  } catch (err) {
    rowError[id] = friendly(err).text
  }
}

onMounted(load)
</script>
