<!--
  AI Center → Assistant (docs/assistant/ASSISTANT_PLAN.md, "Built A2";
  UX_PLAN.md, U3): the built-in assistant. A question goes to POST /api/v1/assistant/ask, which
  holds the request until the answer is ready (up to 60 s, no streaming), so
  the tab shows a plain "working" state meanwhile. The assistant reads and
  proposes — it never changes anything: "I proposed X" is a link to the
  Proposals tab, where the person reviews and applies (PRINCIPLES.md,
  "Preview and confirm"). The conversation lives only in this browser tab
  (sessionStorage, cleared with the tab or the "Clear" button) and is sent
  along as `history`; the box stores none of it. Everything in an answer —
  the text, step titles, sources — is text from the model or the box: plain
  text, never markup.
-->
<template>
  <div class="mt-5 grid gap-5 lg:grid-cols-[minmax(0,1fr)_18rem]">
    <div class="min-w-0">
      <p v-if="statusError" class="text-[13px] text-warn" role="alert">{{ statusError }}</p>
      <p v-else-if="notConfigured" class="rounded-sm border border-dashed border-line px-4 py-3 text-[13.5px] text-muted" data-test="not-configured">
        {{ t('ask.notConfigured') }}
        <RouterLink to="/settings/ai" class="text-accent underline" data-test="not-configured-link">{{ t('ask.notConfiguredLink') }}</RouterLink>
      </p>
      <p v-if="status && status.budgetLimit > 0" class="mt-2 text-[12.5px] text-faint" data-test="budget">
        {{ t('ask.budget', { used: num(status.budgetUsed), limit: num(status.budgetLimit) }) }}
        <span v-if="status.budgetUsed >= status.budgetLimit" class="text-warn"> — {{ t('ask.state.daily_budget') }}</span>
      </p>

      <!-- What the assistant can do, up front (decision 4): open until the first question, then one click away. On a phone it is folded from the start, so the question field is on the first screen. -->
      <details :open="!turns.length && !narrow" class="mt-3 rounded-sm border border-line-soft bg-tile px-4 py-3" data-test="can-do">
        <summary :class="turns.length || narrow ? 'cursor-pointer text-[13px] text-accent' : 'cursor-pointer text-[15px] font-semibold text-text'">{{ t('ask.can.title') }}</summary>
        <p class="mt-1 text-[13px] text-muted">{{ t('ask.can.lead') }}</p>
        <div class="mt-3 grid gap-3 md:grid-cols-3">
          <div v-for="g in canGroups" :key="g">
            <h3 class="text-[12.5px] font-semibold text-text">{{ t(`ask.can.${g}.title`) }}</h3>
            <ul class="mt-1 flex flex-col gap-0.5 text-[12.5px] text-muted">
              <li v-for="n in canCount[g]" :key="n">{{ t(`ask.can.${g}.i${n}`) }}</li>
            </ul>
          </div>
        </div>
        <p class="mt-3 text-[12.5px] text-muted" data-test="extensions-note">{{ t('ask.can.extensions') }}</p>
        <p class="mt-1 text-[12px] text-faint">{{ t('ask.privacy') }}</p>
      </details>

      <ul v-if="!turns.length" class="mt-3 flex flex-wrap gap-2" :aria-label="t('ask.starters.label')" data-test="starters">
        <li v-for="n in 4" :key="n">
          <button
            type="button"
            class="rounded-full border border-line px-3 py-1 text-[13px] text-muted hover:bg-tile-2 disabled:opacity-60"
            :disabled="notConfigured"
            @click="useStarter(t(`ask.starters.s${n}`))"
          >
            {{ t(`ask.starters.s${n}`) }}
          </button>
        </li>
      </ul>

      <ol v-if="turns.length" class="mt-4 flex flex-col gap-3" :aria-label="t('ask.conversation')">
        <li v-for="(turn, i) in turns" :key="i" class="rounded-sm border border-line bg-tile p-4" :data-test="`turn-${i}`">
          <p class="text-[12.5px] font-semibold text-muted">{{ t('ask.you') }}</p>
          <p class="mt-0.5 whitespace-pre-wrap break-words text-[14px] text-text">{{ turn.question }}</p>
          <template v-if="turn.answer">
            <p class="mt-3 text-[12.5px] font-semibold text-muted">{{ t('ask.assistant') }}</p>
            <p v-if="turn.answer.text" class="mt-0.5 whitespace-pre-wrap break-words text-[14px] text-text" data-test="answer-text">{{ turn.answer.text }}</p>
            <p v-if="turn.answer.truncated" class="mt-1 text-[12.5px] text-faint">{{ t('ask.truncated') }}</p>
            <p v-if="turn.answer.state !== 'answered'" class="mt-1.5 text-[13px] text-warn" :data-test="`state-${turn.answer.state}`">{{ stateText(turn.answer.state) }}</p>
          </template>

          <!-- Only the newest answer still has its steps, sources and cards (they are not kept in the tab's storage). -->
          <template v-if="turn.answer && turn.detail">
            <div v-if="turn.answer.proposals.length" class="mt-3 flex flex-col gap-2" data-test="proposed">
              <AssistantProposalCard
                v-for="p in turn.answer.proposals"
                :key="p.id"
                :id="p.id"
                :capability="p.capability"
                :title="capabilityLabel(p.capability, p.title)"
                :proposal="waiting.find((w) => w.id === p.id)"
                :unknown="waitingError"
                @changed="loadWaiting"
                @open-inbox="emit('openProposals')"
              />
            </div>

            <details v-if="turn.answer.steps.length" class="mt-3" data-test="steps">
              <summary class="cursor-pointer text-[13px] text-accent">{{ t('ask.steps', { n: turn.answer.steps.length }) }}</summary>
              <ul class="mt-1.5 flex flex-col gap-0.5 text-[12.5px] text-muted">
                <li v-for="(s, k) in turn.answer.steps" :key="k">
                  {{ capabilityLabel(s.capability, s.title) }}
                  <span v-if="!s.ok" class="text-warn"> — {{ t('ask.stepFailed') }}</span>
                </li>
              </ul>
            </details>

            <details v-if="turn.answer.sources.length" class="mt-2" data-test="sources">
              <summary class="cursor-pointer text-[13px] text-accent">{{ t('ask.sources', { n: turn.answer.sources.length + (turn.answer.moreSources ?? 0) }) }}</summary>
              <ul class="mt-1.5 flex flex-col gap-1 text-[12.5px]">
                <li v-for="(src, k) in turn.answer.sources" :key="k">
                  <span class="text-faint">{{ t(`ask.kind.${src.kind}`) }}</span>
                  <span class="text-text"> · {{ src.title }}</span>
                  <span v-if="src.detail" class="text-muted"> · {{ src.detail }}</span>
                  <span v-if="src.time" class="text-faint"> · {{ when(src.time) }}</span>
                </li>
              </ul>
              <p v-if="turn.answer.moreSources" class="mt-1 text-[12px] text-faint">{{ t('ask.moreSources', { n: turn.answer.moreSources }) }}</p>
            </details>
          </template>
        </li>
      </ol>

      <!-- The one live region: announces "working", then the state of the answer. -->
      <div class="mt-3 min-h-5 text-[13px] text-muted" role="status" aria-live="polite" data-test="live">
        <template v-if="asking">{{ t('ask.working') }}</template>
        <template v-else-if="announce">{{ announce }}</template>
      </div>

      <p v-if="failure" class="text-[13px] text-warn" :data-test="`failure-${failure}`">{{ failureText(failure) }}<template v-if="failure !== 'notConfigured'"> {{ t('ask.failure.kept') }}</template></p>

      <form class="mt-2 flex flex-col gap-2" @submit.prevent="ask">
        <label for="ask-question" class="text-[13px] font-semibold text-text">{{ t('ask.label') }}</label>
        <p v-if="offered" class="flex flex-wrap items-center gap-2 text-[13px] text-muted" role="status" data-test="ask-offered">
          {{ t('ask.exampleReady') }}
          <button type="button" class="text-accent hover:underline" data-test="ask-offered-use" @click="useOffered">{{ t('ask.exampleUse') }}</button>
        </p>
        <textarea
          id="ask-question"
          ref="box"
          v-model="question"
          rows="3"
          :maxlength="MAX_QUESTION"
          :disabled="notConfigured"
          :placeholder="t('ask.placeholder')"
          class="w-full rounded-sm border border-line bg-field px-3 py-2 text-[14px] text-text"
          @keydown.ctrl.enter.prevent="ask"
          @keydown.meta.enter.prevent="ask"
        />
        <div class="flex flex-wrap items-center gap-3">
          <button type="submit" class="btn-primary" :disabled="asking || notConfigured || !question.trim()">
            {{ asking ? t('ask.working') : t('ask.send') }}
          </button>
          <button v-if="turns.length" type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="asking" @click="clear">
            {{ t('ask.clear') }}
          </button>
          <span class="text-[12px] text-faint">{{ t('ask.shortcut') }}</span>
        </div>
      </form>
    </div>

    <!-- One source of truth: every open proposal, from this chat or elsewhere, also sits in the Inbox. -->
    <aside class="flex flex-col gap-3" :aria-label="t('ask.waiting.title')" data-test="waiting">
      <section class="rounded-sm border border-line bg-tile p-3">
        <div class="flex flex-wrap items-baseline justify-between gap-x-2">
          <h2 class="text-[13.5px] font-semibold text-text">{{ t('ask.waiting.title') }}</h2>
          <RouterLink :to="{ path: '/discovery', query: { tab: 'inbox' } }" class="text-[12.5px] text-accent hover:underline" @click="emit('openProposals')">{{ t('ask.waiting.openInbox') }}</RouterLink>
        </div>
        <p v-if="waitingError" class="mt-2 text-[12.5px] text-warn" role="alert">{{ t('ask.waiting.error') }}</p>
        <p v-else-if="!waiting.length" class="mt-2 text-[12.5px] text-muted" data-test="waiting-empty">{{ t('ask.waiting.empty') }}</p>
        <ul v-else class="mt-2 flex flex-col gap-2">
          <li v-for="w in waiting" :key="w.id" data-test="waiting-item">
            <p class="text-[13px] text-text">{{ waitingLabel(w.capability) }}</p>
            <p class="text-[12px] text-faint">{{ waitingOrigin(w.origin) }}</p>
          </li>
        </ul>
      </section>
      <p class="rounded-sm border border-line-soft px-3 py-2 text-[12.5px] text-muted">{{ t('ask.waiting.note') }}</p>
    </aside>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import AssistantProposalCard from '@/components/discovery/AssistantProposalCard.vue'
import { formatMoment } from '@/lib/format'
import { useProposalsStore } from '@/stores/proposals'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import type { AskAnswer, AskState, AskTurn, AssistantStatus, Proposal } from '@/api/types'

const emit = defineEmits<{ openProposals: [] }>()
const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const proposalsStore = useProposalsStore()

const narrow = typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(max-width: 767px)').matches
const canGroups = ['look', 'propose', 'notHere'] as const
const canCount = { look: 4, propose: 3, notHere: 2 }
// The built-in assistant's token name (agent.TokenName), as in the Inbox.
const BUILT_IN = 'Ask assistant'

// The server accepts at most 10 turns of up to 4,000 characters each.
const MAX_TURNS = 10
const MAX_TEXT = 4000
const MAX_QUESTION = 2000
const STORAGE_KEY = 'dreamhub.ask.turns'

type Failure = 'notConfigured' | 'busy' | 'error'
interface Turn {
  question: string
  answer?: AskAnswer
  detail?: boolean // steps, sources and links are only held for the newest answer
}

const turns = ref<Turn[]>(load())
// "Try it" in the Help panel opens this tab with a question typed in, not sent.
const route = useRoute()
const question = ref(typeof route.query.q === 'string' ? route.query.q.slice(0, 2000) : '')
// A Help example that arrives while this tab is open (?q= changes): it fills an empty
// box, but never replaces what is being typed; it is offered instead. Nothing is sent (W42).
const offered = ref('')
function useOffered() {
  question.value = offered.value
  offered.value = ''
  void nextTick(() => box.value?.focus())
}
watch(
  () => route.query.q,
  (q) => {
    if (typeof q !== 'string' || !q) return
    const text = q.slice(0, 2000)
    if (question.value.trim() === '' || question.value === text) {
      question.value = text
      offered.value = ''
    } else offered.value = text
  },
)
const asking = ref(false)
const announce = ref('')
// A question that got no answer at all is not kept as a turn (three failures
// would be three identical pairs): it goes back into the box, with the reason.
const failure = ref<Failure | null>(null)
const status = ref<AssistantStatus | null>(null)
const statusError = ref('')
const notConfigured = ref(false)
const box = ref<HTMLTextAreaElement | null>(null)
const waiting = ref<Proposal[]>([])
const waitingError = ref(false)

function load(): Turn[] {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw) as { q: string; a?: string; s?: AskState }[]
    return parsed.map((p) => ({
      question: String(p.q),
      answer: p.a !== undefined ? { state: p.s ?? 'answered', text: p.a, steps: [], sources: [], proposals: [], tokensUsed: 0 } : undefined,
    }))
  } catch {
    return []
  }
}

function save() {
  try {
    const out = turns.value.slice(-MAX_TURNS).map((x) => ({ q: x.question, a: x.answer?.text, s: x.answer?.state }))
    sessionStorage.setItem(STORAGE_KEY, JSON.stringify(out))
  } catch {
    // Storage can be blocked; the conversation then lives in memory only.
  }
}

// History for the next question: only answered turns, newest last.
function history(): AskTurn[] {
  const out: AskTurn[] = []
  for (const x of turns.value) {
    if (x.answer?.state !== 'answered' || !x.answer.text) continue
    out.push({ role: 'user', text: x.question.slice(0, MAX_TEXT) }, { role: 'assistant', text: x.answer.text.slice(0, MAX_TEXT) })
  }
  return out.slice(-MAX_TURNS)
}

async function loadWaiting() {
  try {
    waiting.value = (await api.proposals.list()).proposals
    waitingError.value = false
    proposalsStore.set(waiting.value.length)
  } catch {
    // A profile that may not see proposals, or a box that is away.
    waitingError.value = true
  }
}

function useStarter(text: string) {
  question.value = text
  nextTick(() => box.value?.focus())
}

function waitingLabel(id: string): string {
  return te(`proposals.capability.${id}`) ? t(`proposals.capability.${id}`) : id
}
function waitingOrigin(origin: string): string {
  if (origin.startsWith('rule:')) return t('proposals.filter.automations')
  return origin === BUILT_IN ? t('proposals.fromAssistant') : t('proposals.fromExternal', { origin })
}

onMounted(async () => {
  loadWaiting()
  try {
    takeStatus(await api.assistant.status())
    notConfigured.value = !status.value?.configured
  } catch (e) {
    if (e instanceof ApiError && e.code === 'assistant_not_configured') notConfigured.value = true
    else statusError.value = t('ask.statusError')
  }
})

// A status that was read: the budget, the configuration and the error that an
// earlier failed read left behind change together (review finding F-044).
function takeStatus(s: typeof status.value) {
  status.value = s
  // A status that says "not set up" is taken; one that says "set up" does not
  // override what a question just found out.
  if (s && !s.configured) notConfigured.value = true
  statusError.value = ''
}

async function ask() {
  const q = question.value.trim()
  if (!q || asking.value || notConfigured.value) return
  asking.value = true
  announce.value = ''
  failure.value = null
  for (const x of turns.value) x.detail = false
  const sent = history()
  turns.value.push({ question: q })
  const turn = turns.value[turns.value.length - 1] // the reactive proxy
  question.value = ''
  try {
    const answer = await api.assistant.ask(q, sent, locale.value)
    // Read the open list first, so a card is not "settled" for the moment before it arrives.
    if (answer.proposals.length) await loadWaiting()
    turn.answer = answer
    turn.detail = true
    announce.value = answer.state === 'answered' ? t('ask.answered') : stateText(answer.state)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'assistant_not_configured') {
      notConfigured.value = true
      failure.value = 'notConfigured'
    } else if (e instanceof ApiError && e.status === 409) {
      failure.value = 'busy'
    } else {
      failure.value = 'error'
    }
    announce.value = failureText(failure.value)
    const at = turns.value.indexOf(turn)
    if (at >= 0) turns.value.splice(at, 1)
    if (failure.value !== 'notConfigured' && !question.value.trim()) question.value = q
    void nextTick(() => box.value?.focus())
  } finally {
    asking.value = false
    save()
    refreshBudget()
    loadWaiting()
  }
}

async function refreshBudget() {
  try {
    takeStatus(await api.assistant.status())
  } catch {
    // The budget line is a convenience.
  }
}

function clear() {
  turns.value = []
  announce.value = ''
  failure.value = null
  save()
}

function stateText(s: AskState): string {
  return t(`ask.state.${s}`)
}
function failureText(f: Failure): string {
  return t(`ask.failure.${f}`)
}
// Step and proposal labels: DreamHub's own words per capability id when there
// are some, else the catalog's English title (plain text).
function capabilityLabel(id: string, title: string): string {
  const key = `ask.capability.${id.replace(/\./g, '_')}`
  return te(key) ? t(key) : title
}
function num(n: number): string {
  return new Intl.NumberFormat(locale.value).format(n)
}
function when(unix: number): string {
  return formatMoment(unix * 1000, 'dateTime', locale.value, timeZone.value)
}
</script>
