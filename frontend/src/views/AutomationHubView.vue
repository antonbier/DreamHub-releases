<!--
  AutomationHub (docs/assistant/RULES_PLAN.md, R5): the only place where
  anything happens by itself, and always because a person confirmed a rule
  once. A person or an assistant writes a rule; once confirmed it runs
  without any AI. This page lists the rules (in words, stage, last run,
  pause switch), opens the form (generated from the capability catalog) and
  offers ready-made rules. Lowering and raising here moves between notify and
  propose; "run by itself" is raised only in the rule's own confirmation view
  (RunEnvelope.vue). Admin only, absent from the simple view.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="automation" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('automation', 'hub.automation') }}</h1>
    </div>

    <p v-if="!allowed" class="mt-4 text-[14px] text-muted">{{ t('automation.adminOnly') }}</p>

    <template v-else-if="editing">
      <p v-if="draftNotice" class="mt-4 rounded-sm border border-line bg-tile p-3 text-[13.5px] text-text" role="status" data-test="draft-notice">{{ draftNotice }}</p>
      <RuleEditor
        :key="editing.key"
        :catalog="catalog"
        :stored="editing.stored"
        :initial="editing.initial"
        :guided="!editing.stored"
        @cancel="closeEditor"
        @saved="onSaved"
        @deleted="onDeleted"
      />
    </template>

    <template v-else>
      <section class="mt-4 rounded-sm border border-line bg-tile p-4" :aria-label="t('automation.intro.title')">
        <div class="flex items-start justify-between gap-3">
          <h2 class="text-[15px] font-semibold">{{ t('automation.intro.title') }}</h2>
          <button type="button" class="text-[12.5px] text-accent hover:underline" :aria-expanded="introOpen" @click="toggleIntro">
            {{ introOpen ? t('automation.intro.hide') : t('automation.intro.show') }}
          </button>
        </div>
        <template v-if="introOpen">
          <p class="mt-2 text-[13.5px] text-muted">{{ t('automation.intro.lead') }}</p>
          <dl class="mt-2 grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1 text-[13.5px]">
            <dt class="font-semibold">{{ t('automation.stage.notify') }}</dt>
            <dd class="text-muted">{{ t('automation.stageHelp.notify') }}</dd>
            <dt class="font-semibold">{{ t('automation.stage.propose') }}</dt>
            <dd class="text-muted">{{ t('automation.stageHelp.propose') }}</dd>
            <dt class="font-semibold">{{ t('automation.stage.run') }}</dt>
            <dd class="text-muted">{{ t('automation.stageHelp.run') }}</dd>
          </dl>
          <p class="mt-2 text-[13px] text-muted">{{ t('automation.intro.safety') }}</p>
        </template>
      </section>

      <div class="mt-5 flex flex-wrap items-center gap-3">
        <button type="button" class="btn-primary" data-focus-key="new" @click="start()">{{ t('automation.new') }}</button>
        <RouterLink :to="{ path: '/discovery', query: { tab: 'assistant' } }" class="text-[13px] text-accent hover:underline" data-test="describe-assistant">
          {{ t('automation.describeWithAssistant') }}
        </RouterLink>
      </div>

      <p v-if="notice" ref="noticeEl" tabindex="-1" class="mt-4 rounded-sm border border-line-soft bg-tile px-3 py-2 text-[13.5px] text-text outline-none" role="status" data-test="notice">{{ notice }}</p>

      <p v-if="loading" class="mt-5 text-[13px] text-muted">{{ t('common.loading') }}</p>
      <LoadError v-else-if="error" :message="error" @retry="load" />
      <div v-else-if="rules.length === 0" class="mt-5 flex flex-col items-center gap-3 rounded-sm border border-dashed border-line px-6 py-10 text-center">
        <Icon name="automation" :size="28" class="text-faint" />
        <p class="max-w-md text-[14px] text-muted">{{ t('automation.empty') }}</p>
      </div>
      <ul v-else class="mt-5 flex flex-col gap-3">
        <li v-for="r in rules" :key="r.id" class="rounded-sm border border-line bg-tile p-4" :class="r.enabled ? '' : 'opacity-80'">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-baseline gap-x-2">
                <h3 class="text-[15px] font-semibold text-text">{{ r.rule.name }}</h3>
                <span class="text-[12px] text-faint" data-test="number">{{ t('automation.number', { id: r.id }) }}</span>
                <span class="rounded-sm border border-line px-1.5 text-[11.5px] text-muted" data-test="stage">{{ t(`automation.stage.${shownStage(r.rule)}`) }}</span>
              </div>
              <ul class="mt-1.5 flex flex-col gap-0.5 text-[13.5px] text-muted">
                <li v-for="(l, i) in sentence(r)" :key="i">{{ l }}</li>
              </ul>
            </div>
            <label class="flex shrink-0 items-center gap-2 text-[13px] text-text">
              <input type="checkbox" role="switch" :aria-label="t('automation.switchNamed', { name: r.rule.name })" :checked="r.enabled" :disabled="busyId === r.id" @change="toggle(r, ($event.target as HTMLInputElement).checked)" />
              {{ r.enabled ? t('automation.active') : t('automation.paused') }}
            </label>
          </div>
          <p v-if="!r.enabled && r.pausedReason" class="mt-2 text-[12.5px] text-warn" role="status">{{ pausedText(r.pausedReason) }}</p>
          <p class="mt-2 text-[12.5px] text-faint">
            <template v-if="r.lastRun">{{ t('automation.lastRun', { result: runResult(r.lastRun.result), when: when(r.lastRun.at) }) }}</template>
            <template v-else>{{ t('automation.neverRun') }}</template>
            · {{ t('automation.runsToday', { count: r.runsToday, limit: r.rule.limits.perDay }) }}
          </p>
          <div class="mt-3 flex flex-wrap items-center gap-4 text-[13px]">
            <button type="button" class="text-accent hover:underline" :data-focus-key="r.id" :aria-label="t('automation.openNamed', { name: r.rule.name })" @click="edit(r)">{{ t('automation.open') }}</button>
            <button v-if="r.rule.stage === 'propose'" type="button" class="text-accent hover:underline" :disabled="busyId === r.id" :aria-label="t('automation.lowerNamed', { name: r.rule.name })" @click="setStage(r, 'notify')">{{ t('automation.lower') }}</button>
            <button v-else-if="r.rule.stage === 'run'" type="button" class="text-accent hover:underline" :disabled="busyId === r.id" data-test="lower-run" :aria-label="t('automation.lowerToProposalNamed', { name: r.rule.name })" @click="setStage(r, 'propose')">{{ t('automation.lowerToProposal') }}</button>
            <button v-else-if="r.rule.stage === 'notify'" type="button" class="text-accent hover:underline" :disabled="busyId === r.id" :aria-label="t('automation.raiseNamed', { name: r.rule.name })" @click="setStage(r, 'propose')">{{ t('automation.raise') }}</button>
          </div>
          <p v-if="rowError[r.id]" class="mt-2 text-[12.5px] text-warn" role="alert">{{ rowError[r.id] }}</p>
        </li>
      </ul>
      <details v-if="templates.length" class="mt-6" :open="rules.length === 0 && !loading" :aria-label="t('automation.fromTemplate')">
        <summary class="cursor-pointer text-[15px] font-semibold">{{ t('automation.fromTemplate') }}</summary>
        <section v-for="g in templateGroups" :key="g.category" class="mt-3" :data-test="`tpl-group-${g.category}`">
          <h3 class="text-[13px] font-semibold uppercase tracking-wide text-muted">{{ t(`automation.templateCategory.${g.category}`) }}</h3>
          <ul class="mt-2 grid grid-cols-3 gap-3 below-lg:grid-cols-2 below-sm:grid-cols-1">
            <li v-for="tpl in g.templates" :key="tpl.id">
              <button type="button" class="flex h-full w-full flex-col items-start gap-1 rounded-sm border border-line bg-tile p-3 text-start hover:border-accent" :data-test="`tpl-${tpl.id}`" :aria-label="t(`automation.templates.${tpl.id}.name`)" @click="fromTemplate(tpl.id)">
                <span class="text-[14px] font-semibold text-text">{{ t(`automation.templates.${tpl.id}.name`) }}</span>
                <span class="text-[12.5px] text-muted">{{ t(`automation.templates.${tpl.id}.about`) }}</span>
                <span class="mt-1 flex flex-col gap-0.5 text-[12px] text-faint">
                  <span v-for="(l, i) in summary(tpl)" :key="i">{{ l }}</span>
                </span>
              </button>
            </li>
          </ul>
        </section>
      </details>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api } from '@/api/client'
import LoadError from '@/components/LoadError.vue'
import Icon from '@/components/Icon.vue'
import RuleEditor from '@/components/automation/RuleEditor.vue'
import { useAuth } from '@/composables/useAuth'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { useHubLabel } from '@/composables/useHubLabel'
import { formatMoment } from '@/lib/format'
import { availableTemplates, templateGroups as groupTemplates, fieldLabeller, ruleSentence, shownStage, templateSummary, type RuleTemplate } from '@/lib/rules'
import type { RuleCapability, RuleDoc, StoredRule } from '@/api/types'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const { hubTitle } = useHubLabel()
const { timeZone } = useDisplayTimeZone()
const { friendly } = useFriendlyError()
const { can } = useAuth()
const allowed = computed(() => can('automation.manage'))

const rules = ref<StoredRule[]>([])
const catalog = ref<RuleCapability[]>([])
const loading = ref(true)
const error = ref('')
const busyId = ref<number | null>(null)
const rowError = reactive<Record<number, string>>({})
const editing = ref<{ key: number; stored?: StoredRule; initial?: RuleDoc } | null>(null)
let editKey = 0

const INTRO_KEY = 'dreamhub.automation.introHidden'
// What the person chose; until they chose, the intro is open only while there
// is nothing else to look at (no rule yet), so it does not push the rules down.
function readIntro(): boolean | null {
  try {
    const v = localStorage.getItem(INTRO_KEY)
    return v === null ? null : v !== '1'
  } catch {
    return null
  }
}
const introPref = ref<boolean | null>(readIntro())
const introOpen = computed(() => introPref.value ?? rules.value.length === 0)
function toggleIntro() {
  introPref.value = !introOpen.value
  try {
    localStorage.setItem(INTRO_KEY, introPref.value ? '0' : '1')
  } catch {
    // Not remembered; the toggle still works for this visit.
  }
}

const templates = computed(() => availableTemplates(catalog.value))
const templateGroups = computed(() => groupTemplates(catalog.value))

function capLabel(id: string, fallback: string): string {
  return te(`automation.capability.${id}`) ? t(`automation.capability.${id}`) : fallback
}
const fieldName = fieldLabeller((k) => t(k), (k) => te(k))
function sentence(r: StoredRule): string[] {
  // The stage line is the badge's job on the list.
  return ruleSentence(r.rule, catalog.value, (k, p) => t(k, p ?? {}), locale.value, capLabel, fieldName).slice(0, -1)
}
function when(iso: string): string {
  return formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)
}
function runResult(r: string): string {
  return te(`automation.run.${r}`) ? t(`automation.run.${r}`) : r
}
function pausedText(reason: string): string {
  const key = `automation.pausedBecause.${reason}`
  return te(key) ? t(key) : t('automation.pausedBecause.person')
}

async function load() {
  loading.value = true
  try {
    const [list, cat] = await Promise.all([api.rules.list(), api.rules.catalog()])
    rules.value = list.rules
    catalog.value = cat.capabilities
    error.value = ''
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    loading.value = false
  }
}

// Where the editor was opened from, so leaving it hands the focus back there (F-075).
let openedFrom = 'new'
function start(initial?: RuleDoc) {
  openedFrom = 'new'
  editing.value = { key: ++editKey, initial }
}
function edit(r: StoredRule) {
  openedFrom = String(r.id)
  editing.value = { key: ++editKey, stored: r }
}
async function closeEditor() {
  editing.value = null
  await nextTick()
  const all = Array.from(document.querySelectorAll<HTMLElement>('[data-focus-key]'))
  ;(all.find((el) => el.dataset.focusKey === openedFrom) ?? all.find((el) => el.dataset.focusKey === 'new'))?.focus()
}
function fromTemplate(id: string) {
  const tpl = templates.value.find((x) => x.id === id)
  if (tpl) start(tpl.build((k, p) => t(k, p ?? {})))
}
function summary(tpl: RuleTemplate): string[] {
  return templateSummary(tpl.build((k, p) => t(k, p ?? {})), catalog.value, (k, p) => t(k, p ?? {}), locale.value, capLabel, fieldName)
}

function replace(updated: StoredRule) {
  const i = rules.value.findIndex((x) => x.id === updated.id)
  if (i >= 0) rules.value[i] = updated
}

async function toggle(r: StoredRule, enabled: boolean) {
  busyId.value = r.id
  rowError[r.id] = ''
  try {
    replace((await api.rules.setEnabled(r.id, enabled)).rule)
  } catch (err) {
    rowError[r.id] = friendly(err).text
    await load()
  } finally {
    busyId.value = null
  }
}

async function setStage(r: StoredRule, stage: 'notify' | 'propose') {
  busyId.value = r.id
  rowError[r.id] = ''
  try {
    replace((await api.rules.setStage(r.id, stage)).rule)
  } catch (err) {
    rowError[r.id] = friendly(err).text
  } finally {
    busyId.value = null
  }
}

// What just happened, said where the list is: the page lands back on the list
// after the form, and a changed badge alone is easy to miss.
const notice = ref('')
const noticeEl = ref<HTMLElement | null>(null)
async function say(text: string) {
  notice.value = text
  await nextTick()
  noticeEl.value?.focus()
  noticeEl.value?.scrollIntoView?.({ block: 'nearest' })
}
async function onSaved(rule: StoredRule) {
  editing.value = null
  await load()
  const name = rule.rule.name
  await say(rule.rule.stage === 'run' ? t('automation.notice.runs', { name, runs: rule.rule.limits.perDay }) : t('automation.notice.saved', { name }))
}
async function onDeleted() {
  editing.value = null
  await load()
  await say(t('automation.notice.deleted'))
}

onMounted(async () => {
  if (!allowed.value) {
    loading.value = false
    return
  }
  await load()
  openWantedTemplate()
})

// "Try it" in the Help panel: /automation?template=recordingFinished starts that
// template's wizard, on arrival and when the address changes on this page. A rule
// that is being written is not replaced: the person is told instead. The link is
// consumed, so the same example can be tried again, and it only opens the wizard
// (nothing is saved or switched on by following it).
const draftNotice = ref('')
watch(editing, (e) => {
  if (!e) draftNotice.value = ''
})
function openWantedTemplate() {
  const wanted = route.query.template
  if (typeof wanted !== 'string' || loading.value) return
  const { template: _drop, ...rest } = route.query
  void _drop
  void router.replace({ query: rest })
  if (editing.value) draftNotice.value = t('automation.notice.draftOpen')
  else fromTemplate(wanted)
}
watch(
  () => route.query.template,
  (wanted) => {
    if (typeof wanted === 'string') openWantedTemplate()
  },
)
</script>
