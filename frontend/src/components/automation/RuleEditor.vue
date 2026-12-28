<!--
  A rule's page (RULES_PLAN.md, "UI"): the form, generated from the capability
  catalog so a new capability needs no change here; the rule in plain words;
  a dry run; and, for a saved rule, its run history. Saving is the one
  confirmation the plan asks for: "Review and save" checks the rule on the
  server, restates it (what it can touch, the limits, a dry run), and only
  "Save rule" stores it. Nothing here applies anything to the box. The third
  stage, "Run by itself", opens its own view (RunEnvelope.vue): the envelope
  of the saved rule, confirmed on its own, never as a side effect of saving.
-->
<template>
  <div class="mt-5">
    <button type="button" class="text-[13px] text-accent hover:underline" @click="emit('cancel')"><span class="inline-block rtl:-scale-x-100" aria-hidden="true">←</span> {{ t('automation.back') }}</button>
    <h2 ref="titleEl" tabindex="-1" class="mt-2 text-[20px] font-bold outline-none">{{ stored ? t('automation.editTitle') : t('automation.newTitle') }}</h2>
    <p v-if="guided && step !== 'envelope'" class="sr-only" role="status" data-test="step-live">{{ t('automation.wizard.live', { n: stepNumber, name: t(`automation.wizard.step.${currentStep}`) }) }}</p>
    <button v-if="stored && step === 'edit'" type="button" class="mt-1 text-[13px] text-accent hover:underline" data-test="to-history" @click="historyEl?.scrollIntoView?.({ block: 'start' })">{{ t('automation.history.jump') }}</button>

    <!-- The guided steps: when, then, review (new automations only) -->
    <ol v-if="guided && step !== 'envelope'" class="mt-3 flex flex-wrap gap-2 text-[13px]" data-test="wizard-steps" :aria-label="t('automation.wizard.steps')">
      <li
        v-for="(s, i) in WIZARD_STEPS"
        :key="s"
        class="flex items-center gap-2 rounded-sm border px-2.5 py-1"
        :class="s === currentStep ? 'border-accent text-text' : 'border-line text-muted'"
        :aria-current="s === currentStep ? 'step' : undefined"
      >
        <span class="font-semibold">{{ i + 1 }}</span>
        {{ t(`automation.wizard.step.${s}`) }}
      </li>
    </ol>

    <!-- The confirmation -->
    <section v-if="step === 'confirm'" class="mt-4 flex flex-col gap-4" :aria-label="t('automation.confirm.title')">
      <RuleConfirmation :rule="doc" :catalog="catalog" :dry="dry" side-by-side />
      <p v-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>
      <div class="flex flex-wrap gap-3">
        <button type="button" class="btn-primary" :disabled="busy || !!dry?.invalid?.length" @click="save">
          {{ busy ? t('common.loading') : t('automation.confirm.save') }}
        </button>
        <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="busy" @click="backToEdit">
          {{ t('automation.confirm.edit') }}
        </button>
      </div>
    </section>

    <!-- The envelope of the run stage -->
    <RunEnvelope v-else-if="step === 'envelope' && stored" :rule-id="stored.id" :catalog="catalog" @confirmed="emit('saved', $event)" @cancel="step = 'edit'" />

    <!-- The form -->
    <form v-else class="mt-4 flex flex-col gap-5" @submit.prevent="onSubmit">
      <p v-if="guided" class="text-[13.5px] text-muted" data-test="step-help">{{ t(`automation.wizard.help.${wstep}`) }}</p>
      <div v-show="showStep('then')">
        <label class="block text-[13px] font-semibold" for="rule-name">{{ t('automation.form.name') }}</label>
        <input id="rule-name" v-model="doc.name" type="text" maxlength="100" class="mt-1 w-full max-w-md rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
      </div>

      <fieldset v-show="showStep('when')" class="rounded-sm border border-line p-4">
        <legend class="px-1 text-[13.5px] font-semibold">{{ t('automation.form.when') }}</legend>
        <div class="flex flex-wrap gap-4 text-[13.5px]">
          <label class="flex items-center gap-2"><input v-model="triggerKind" type="radio" value="event" /> {{ t('automation.form.triggerEvent') }}</label>
          <label class="flex items-center gap-2"><input v-model="triggerKind" type="radio" value="time" /> {{ t('automation.form.triggerTime') }}</label>
        </div>
        <div v-if="triggerKind === 'event'" class="mt-3">
          <label class="block text-[12.5px] text-muted" for="rule-event">{{ t('automation.form.event') }}</label>
          <select id="rule-event" v-model="doc.trigger.event" class="mt-1 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" @change="doc.trigger.where = {}">
            <option value="" disabled>{{ t('automation.form.choose') }}</option>
            <option v-for="c in events" :key="c.id" :value="c.id">{{ label(c) }}</option>
          </select>
          <p v-if="eventCap" class="mt-1 text-[12.5px] text-faint">{{ capHelp(eventCap) }}</p>
          <div v-if="params.length" class="mt-3">
            <p class="text-[12.5px] text-muted">{{ t('automation.form.where') }}</p>
            <div v-for="p in params" :key="p.name" class="mt-1.5 flex flex-wrap items-center gap-2 text-[13px]">
              <span class="w-28 shrink-0 text-muted">{{ field(p.name) }}</span>
              <select :aria-label="field(p.name)" :value="whereKind(p.name)" class="rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setWhere(p.name, ($event.target as HTMLSelectElement).value, whereText(p.name))">
                <option value="">{{ t('automation.form.any') }}</option>
                <option value="eq">{{ t('automation.op.eq') }}</option>
                <option value="contains">{{ t('automation.sentence.containsLabel') }}</option>
                <option value="in">{{ t('automation.op.in') }}</option>
              </select>
              <input v-if="whereKind(p.name)" :aria-label="field(p.name)" :value="whereText(p.name)" type="text" class="min-w-0 flex-1 rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setWhere(p.name, whereKind(p.name), ($event.target as HTMLInputElement).value)" />
            </div>
          </div>
        </div>
        <div v-else class="mt-3">
          <label class="block text-[12.5px] text-muted" for="rule-time">{{ t('automation.form.time') }}</label>
          <input id="rule-time" v-model="doc.trigger.time" type="time" class="mt-1 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
          <p class="mt-1 text-[12.5px] text-faint">{{ t('automation.form.timeHint') }}</p>
        </div>
      </fieldset>

      <fieldset v-show="showStep('when')" class="rounded-sm border border-line p-4">
        <legend class="px-1 text-[13.5px] font-semibold">{{ t('automation.form.conditions') }}</legend>
        <p class="text-[12.5px] text-faint">{{ t('automation.form.conditionsHint') }}</p>
        <div v-for="(c, i) in doc.conditions" :key="i" class="mt-3 rounded-sm border border-line-soft p-3">
          <div class="flex flex-wrap items-center gap-2 text-[13px]">
            <select :aria-label="inRow('read', i)" :value="c.read" class="rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setRead(c, ($event.target as HTMLSelectElement).value)">
              <option value="" disabled>{{ t('automation.form.choose') }}</option>
              <option v-for="r in reads" :key="r.id" :value="r.id">{{ label(r) }}</option>
            </select>
            <select :aria-label="inRow('field', i)" :value="c.field" class="rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setField(c, ($event.target as HTMLSelectElement).value)">
              <option value="" disabled>{{ t('automation.form.choose') }}</option>
              <option v-for="f in readFields(byId(catalog, c.read))" :key="f.name" :value="f.name">{{ field(f.name) }}</option>
            </select>
            <select :aria-label="inRow('op', i)" v-model="c.op" class="rounded-sm border border-line bg-field px-2 py-1 text-text">
              <option v-for="o in opsFor(condType(c))" :key="o" :value="o">{{ t(`automation.op.${o}`) }}</option>
            </select>
            <input :aria-label="inRow('value', i)" :value="condValue(c)" type="text" class="w-32 rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setCondValue(c, ($event.target as HTMLInputElement).value)" />
            <input :aria-label="inRow('unit', i)" v-model="c.unit" type="text" maxlength="20" :placeholder="t('automation.form.unit')" class="w-20 rounded-sm border border-line bg-field px-2 py-1 text-text" />
            <button type="button" class="text-[12.5px] text-accent hover:underline" :aria-label="inRow('remove', i)" @click="doc.conditions.splice(i, 1)">{{ t('automation.form.remove') }}</button>
          </div>
          <div v-for="f in inputFields(byId(catalog, c.read))" :key="f.name" class="mt-2 flex items-center gap-2 text-[13px]">
            <label class="w-28 shrink-0 text-muted" :for="`c${i}-${f.name}`">{{ field(f.name) }}</label>
            <input :id="`c${i}-${f.name}`" :value="showValue(c.input?.[f.name])" type="text" class="min-w-0 flex-1 rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setCondInput(c, f, ($event.target as HTMLInputElement).value)" />
          </div>
        </div>
        <button type="button" class="mt-3 text-[13px] text-accent hover:underline" :disabled="doc.conditions.length >= 10" @click="addCondition">+ {{ t('automation.form.addCondition') }}</button>
      </fieldset>

      <fieldset v-show="showStep('then')" class="rounded-sm border border-line p-4">
        <legend class="px-1 text-[13.5px] font-semibold">{{ t('automation.form.then') }}</legend>
        <div v-for="(a, i) in doc.actions" :key="i" class="mt-2 rounded-sm border border-line-soft p-3 first:mt-0">
          <div class="flex flex-wrap items-center gap-2 text-[13px]">
            <select :aria-label="inRow('actionKind', i)" :value="actionKind(a)" class="rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setActionKind(i, ($event.target as HTMLSelectElement).value)">
              <option value="notify">{{ t('automation.form.actionNotify') }}</option>
              <option value="plan">{{ t('automation.form.actionPlan') }}</option>
              <option value="wait">{{ t('automation.form.actionWait') }}</option>
            </select>
            <select v-if="a.plan !== undefined" :aria-label="inRow('actionPlan', i)" :value="a.plan" class="rounded-sm border border-line bg-field px-2 py-1 text-text" @change="a.plan = ($event.target as HTMLSelectElement).value; a.input = {}">
              <option value="" disabled>{{ t('automation.form.choose') }}</option>
              <option v-for="p in plans" :key="p.id" :value="p.id">{{ label(p) }}</option>
            </select>
            <input v-if="a.notify !== undefined" v-model="a.notify" :aria-label="inRow('text', i)" type="text" maxlength="200" class="min-w-48 flex-1 rounded-sm border border-line bg-field px-2 py-1 text-text" />
            <template v-if="a.wait !== undefined">
              <input v-model.number="a.wait" :aria-label="inRow('seconds', i)" type="number" min="1" max="120" class="w-24 rounded-sm border border-line bg-field px-2 py-1 text-text" />
              <span class="text-muted">{{ t('automation.form.secondsUnit') }}</span>
            </template>
            <button type="button" class="text-[12.5px] text-accent hover:underline" :disabled="doc.actions.length <= 1" :aria-label="inRow('remove', i)" @click="doc.actions.splice(i, 1)">{{ t('automation.form.remove') }}</button>
          </div>
          <div v-if="a.notify !== undefined && params.length" class="mt-1.5 text-[12.5px] text-muted">
            {{ t('automation.form.insert') }}
            <button v-for="p in params" :key="p.name" type="button" class="me-2 text-accent hover:underline" @click="a.notify = (a.notify ?? '') + ' $trigger.' + p.name">{{ field(p.name) }}</button>
          </div>
          <template v-if="a.plan">
            <div v-for="f in inputFields(byId(catalog, a.plan))" :key="f.name" class="mt-2 flex flex-wrap items-center gap-2 text-[13px]">
              <label class="w-28 shrink-0 text-muted" :for="`a${i}-${f.name}`">{{ field(f.name) }}<span v-if="f.required" aria-hidden="true"> *</span></label>
              <!-- A fixed choice as a list, yes/no as a box; a value taken from the event stays text. -->
              <select v-if="f.enum && !isReference(a.input?.[f.name])" :id="`a${i}-${f.name}`" :value="showValue(a.input?.[f.name])" class="min-w-0 flex-1 rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setActionInput(a, f, ($event.target as HTMLSelectElement).value)">
                <option value="">{{ t('automation.form.byDefault') }}</option>
                <option v-for="v in f.enum" :key="v" :value="v">{{ enumLabel(f.name, v) }}</option>
              </select>
              <span v-else-if="f.type === 'boolean' && !isReference(a.input?.[f.name])" class="flex min-w-0 flex-1 items-center">
                <input :id="`a${i}-${f.name}`" type="checkbox" class="rounded-sm" :checked="a.input?.[f.name] === true" @change="setActionInput(a, f, ($event.target as HTMLInputElement).checked ? 'true' : f.required ? 'false' : '')" />
              </span>
              <input v-else :id="`a${i}-${f.name}`" :value="showValue(a.input?.[f.name])" type="text" class="min-w-0 flex-1 rounded-sm border border-line bg-field px-2 py-1 text-text" @change="setActionInput(a, f, ($event.target as HTMLInputElement).value)" />
              <select v-if="params.length" :aria-label="t('automation.form.fromEvent')" class="rounded-sm border border-line bg-field px-2 py-1 text-text" @change="fromEvent(a, f, $event)">
                <option value="">{{ t('automation.form.fromEvent') }}</option>
                <option v-for="p in params" :key="p.name" :value="p.name">{{ field(p.name) }}</option>
              </select>
            </div>
          </template>
        </div>
        <button type="button" class="mt-3 text-[13px] text-accent hover:underline" :disabled="doc.actions.length >= 5" @click="doc.actions.push({ notify: '' })">+ {{ t('automation.form.addAction') }}</button>
      </fieldset>

      <fieldset v-show="showStep('then')" class="rounded-sm border border-line p-4">
        <legend class="px-1 text-[13.5px] font-semibold">{{ t('automation.form.stage') }}</legend>
        <label class="flex items-start gap-2 text-[13.5px]"><input v-model="doc.stage" type="radio" value="notify" class="mt-1" /><span><b>{{ t('automation.stage.notify') }}</b> — {{ t('automation.stageHelp.notify') }}</span></label>
        <label class="mt-2 flex items-start gap-2 text-[13.5px]"><input v-model="doc.stage" type="radio" value="propose" class="mt-1" /><span><b>{{ t('automation.stage.propose') }}</b> — {{ t('automation.stageHelp.propose') }}</span></label>
        <label class="mt-2 flex items-start gap-2 text-[13.5px]" :class="stored && prepares ? '' : 'text-faint'">
          <input type="radio" value="run" class="mt-1" :checked="doc.stage === 'run'" :disabled="!stored || !prepares" data-test="stage-run" @click.prevent="step = 'envelope'" />
          <span><b>{{ t('automation.stage.run') }}</b> — {{ t('automation.stageHelp.run') }}</span>
        </label>
        <p class="mt-1 ps-6 text-[12.5px] text-faint">{{ !stored ? t('automation.stageHelp.runSaveFirst') : !prepares ? t('automation.stageHelp.runNeedsPlan') : t('automation.stageHelp.runEdit') }}</p>
      </fieldset>

      <fieldset v-show="showStep('then')" class="rounded-sm border border-line p-4">
        <legend class="px-1 text-[13.5px] font-semibold">{{ t('automation.form.limits') }}</legend>
        <p class="text-[12.5px] text-faint">{{ t('automation.form.limitsHint') }}</p>
        <div class="mt-2 flex flex-wrap gap-4 text-[13px]">
          <label class="flex items-center gap-2">{{ t('automation.form.perDay') }} <input v-model.number="doc.limits.perDay" type="number" min="1" max="1000" class="w-24 rounded-sm border border-line bg-field px-2 py-1 text-text" /></label>
          <label v-if="prepares" class="flex items-center gap-2">{{ t('automation.form.maxChanges') }} <input v-model.number="doc.limits.maxChanges" type="number" min="1" max="50" class="w-24 rounded-sm border border-line bg-field px-2 py-1 text-text" /></label>
        </div>
      </fieldset>

      <section class="rounded-sm border border-line-soft bg-bg p-4" :aria-label="t('automation.form.inWords')">
        <p class="text-[12px] text-faint">{{ t('automation.form.inWords') }}</p>
        <ul class="mt-1 flex flex-col gap-0.5 text-[14px] text-text" data-test="sentence-live">
          <li v-for="(l, i) in sentence" :key="i">{{ l }}</li>
        </ul>
      </section>

      <ul v-if="issues.length" class="list-disc ps-5 text-[13px] text-warn" role="alert">
        <li v-for="(i, n) in issues" :key="n">{{ issueWhere(i.path, t) }}: {{ i.message }}</li>
      </ul>
      <p v-else-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>

      <p v-if="wizardError" class="text-[13px] text-warn" role="alert" data-test="wizard-error">{{ wizardError }}</p>

      <div class="flex flex-wrap gap-3">
        <button v-if="guided && wstep === 'when'" type="button" class="btn-primary" data-test="wizard-next" @click="nextStep">{{ t('automation.wizard.next') }}</button>
        <button v-else type="submit" class="btn-primary" :disabled="busy">{{ busy ? t('common.loading') : t('automation.form.review') }}</button>
        <button v-if="guided && wstep === 'then'" type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" data-test="wizard-back" @click="wstep = 'when'">{{ t('automation.wizard.back') }}</button>
        <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="busy" @click="emit('cancel')">{{ t('automation.cancel') }}</button>
      </div>
    </form>

    <!-- History of a saved rule -->
    <section v-if="stored && step === 'edit'" ref="historyEl" class="mt-8" :aria-label="t('automation.history.title')">
      <div class="flex items-center gap-3">
        <h3 class="text-[16px] font-semibold">{{ t('automation.history.title') }}</h3>
        <button type="button" class="text-[13px] text-accent hover:underline" :disabled="busy" @click="checkSaved">{{ t('automation.history.check') }}</button>
      </div>
      <DryRunResult v-if="savedDry" class="mt-3" :result="savedDry" />
      <p v-if="runs.length === 0" class="mt-2 text-[13px] text-muted">{{ t('automation.history.empty') }}</p>
      <ul v-else class="mt-2 flex flex-col gap-1.5 text-[13px]">
        <li v-for="r in runs" :key="r.id" class="flex flex-wrap gap-x-2">
          <span class="text-faint">{{ formatMoment(new Date(r.at), 'dateTime', locale, timeZone) }}</span>
          <span class="font-semibold text-text">{{ runResult(r.result) }}</span>
          <span v-if="r.detail" class="min-w-0 break-words text-muted">{{ runDetail(r.detail, (k, p) => t(k, p ?? {}), te) }}</span>
        </li>
      </ul>
      <button
        type="button"
        class="mt-6 text-[13px]"
        :class="confirmingDelete ? 'text-warn' : 'text-accent hover:underline'"
        @click="remove"
      >
        {{ confirmingDelete ? t('automation.confirmDelete') : t('automation.delete') }}
      </button>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import DryRunResult from '@/components/automation/DryRunResult.vue'
import RuleConfirmation from '@/components/automation/RuleConfirmation.vue'
import RunEnvelope from '@/components/automation/RunEnvelope.vue'
import { formatMoment } from '@/lib/format'
import { runDetail } from '@/lib/ruleRunDetail'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useFriendlyError } from '@/composables/useFriendlyError'
import {
  opsFor,
  emptyRule,
  byId,
  eventParams,
  inputFields,
  isReference,
  parseValue,
  readFields,
  ruleSentence,
  showValue,
  issueWhere,
  type FieldInfo,
} from '@/lib/rules'
import type { RuleAction, RuleCapability, RuleCondition, RuleDoc, RuleDryRun, RuleIssue, RuleMatch, RuleRunInfo, StoredRule } from '@/api/types'

const props = defineProps<{ catalog: RuleCapability[]; stored?: StoredRule; initial?: RuleDoc; guided?: boolean }>()
const emit = defineEmits<{ saved: [rule: StoredRule]; cancel: []; deleted: [] }>()

const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { friendly } = useFriendlyError()

const doc = reactive<RuleDoc>(JSON.parse(JSON.stringify(props.stored?.rule ?? props.initial ?? emptyRule())))
// maxChanges as loaded: a stored maxItems equal to it is the server's default,
// not a choice (the form has no field for it).
const loadedMaxChanges = doc.limits.maxChanges
const triggerKind = ref<'event' | 'time'>(doc.trigger.time !== undefined ? 'time' : 'event')
const step = ref<'edit' | 'confirm' | 'envelope'>('edit')

// The guided flow (new automations): `wstep` is the form's part on show, the
// confirmation is the third step. A saved rule is edited as one plain form.
const WIZARD_STEPS = ['when', 'then', 'review'] as const
const wstep = ref<'when' | 'then'>('when')
const wizardError = ref('')
const currentStep = computed(() => (step.value === 'confirm' ? 'review' : wstep.value))
const stepNumber = computed(() => WIZARD_STEPS.indexOf(currentStep.value) + 1)
// A step change removes the button that was pressed, which would drop the
// keyboard focus on the page: the focus goes to the title, and the live
// region above says which step this is.
const titleEl = ref<HTMLElement | null>(null)
const historyEl = ref<HTMLElement | null>(null)
watch(currentStep, async () => {
  if (!props.guided) return
  await nextTick()
  titleEl.value?.focus()
})
const showStep = (s: 'when' | 'then') => !props.guided || wstep.value === s

function nextStep() {
  const tr = doc.trigger
  if (triggerKind.value === 'event' ? !tr.event : !tr.time) {
    wizardError.value = t('automation.wizard.needTrigger')
    return
  }
  wizardError.value = ''
  wstep.value = 'then'
}
function onSubmit() {
  if (props.guided && wstep.value === 'when') nextStep()
  else review()
}
function backToEdit() {
  step.value = 'edit'
  if (props.guided) wstep.value = 'then'
}
const busy = ref(false)
const error = ref('')
const issues = ref<RuleIssue[]>([])
const dry = ref<RuleDryRun | null>(null)
const savedDry = ref<RuleDryRun | null>(null)
const runs = ref<RuleRunInfo[]>([])
const confirmingDelete = ref(false)

watch(triggerKind, (k) => {
  if (k === 'time') doc.trigger = { time: doc.trigger.time ?? '03:00' }
  else doc.trigger = { event: doc.trigger.event ?? '' }
})

// ---- catalog ----
const sorted = (kind: RuleCapability['kind']) => props.catalog.filter((c) => c.kind === kind).sort((a, b) => label(a).localeCompare(label(b), locale.value))
const events = computed(() => sorted('event'))
// Reads about extensions and rules say nothing a rule could act on; one that
// a stored rule already uses stays, so it can still be read and changed.
const reads = computed(() => sorted('read').filter((c) => !/^(extension|rule)\./.test(c.id) || doc.conditions.some((x) => x.read === c.id)))
const plans = computed(() => sorted('plan'))
const eventCap = computed(() => byId(props.catalog, doc.trigger.event))
const params = computed<FieldInfo[]>(() => eventParams(eventCap.value))

function label(c: RuleCapability): string {
  return capLabel(c.id, c.title)
}
// The catalog's own description is English and ends in a list of parameter names;
// the events that ship with DreamHub have a sentence in each language.
function capHelp(c: RuleCapability): string {
  return te(`automation.capabilityHelp.${c.id}`) ? t(`automation.capabilityHelp.${c.id}`) : c.description
}
function capLabel(id: string, fallback: string): string {
  return te(`automation.capability.${id}`) ? t(`automation.capability.${id}`) : fallback
}
// The same control in every row has the same name; the row number tells them apart.
function inRow(key: string, i: number): string {
  return t('automation.form.inRow', { what: t(`automation.form.${key}`), n: i + 1 })
}
function field(name: string): string {
  return te(`automation.field.${name}`) ? t(`automation.field.${name}`) : name
}
// A fixed value of a capability's input in words, else as the catalog has it.
function enumLabel(name: string, v: string): string {
  return te(`automation.enum.${name}.${v}`) ? t(`automation.enum.${name}.${v}`) : v
}
function runResult(r: string): string {
  return te(`automation.run.${r}`) ? t(`automation.run.${r}`) : r
}

// "Changes per run" means nothing to a rule that only tells
const prepares = computed(() => doc.actions.some((a) => a.plan !== undefined))
const sentence = computed(() => ruleSentence(doc, props.catalog, (k, p) => t(k, p ?? {}), locale.value, capLabel, field))

// ---- where filters ----
function whereKind(name: string): '' | 'eq' | 'in' | 'contains' {
  const m = doc.trigger.where?.[name]
  if (m === undefined) return ''
  if (typeof m === 'object' && m !== null) return 'in' in m ? 'in' : 'contains'
  return 'eq'
}
function whereText(name: string): string {
  const m = doc.trigger.where?.[name]
  if (m === undefined) return ''
  if (typeof m === 'object' && m !== null) return 'in' in m ? m.in.join(', ') : m.contains
  return String(m)
}
function setWhere(name: string, kind: string, text: string) {
  const where: Record<string, RuleMatch> = { ...(doc.trigger.where ?? {}) }
  const type = params.value.find((p) => p.name === name)?.type ?? 'string'
  const one = (s: string) => parseValue(s, type) as string | number | boolean
  if (kind === '') delete where[name]
  else if (kind === 'eq') where[name] = one(text)
  else if (kind === 'contains') where[name] = { contains: text }
  else where[name] = { in: text.split(',').map((s) => s.trim()).filter(Boolean).map(one) }
  doc.trigger.where = where
}

// ---- conditions ----
function addCondition() {
  doc.conditions.push({ read: '', field: '', op: 'eq', value: '' })
}
function setRead(c: RuleCondition, id: string) {
  c.read = id
  c.field = ''
  c.input = undefined
}
function condType(c: RuleCondition) {
  return readFields(byId(props.catalog, c.read)).find((f) => f.name === c.field)?.type
}
function setField(c: RuleCondition, name: string) {
  c.field = name
  if (!opsFor(condType(c)).includes(c.op)) c.op = 'eq'
}
function condValue(c: RuleCondition): string {
  return Array.isArray(c.value) ? c.value.join(', ') : showValue(c.value)
}
function setCondValue(c: RuleCondition, text: string) {
  const type = condType(c) ?? 'string'
  if (c.op === 'in') c.value = text.split(',').map((s) => s.trim()).filter(Boolean).map((s) => parseValue(s, type) as string | number | boolean)
  else c.value = (parseValue(text, type) ?? '') as string | number | boolean
}
function setCondInput(c: RuleCondition, f: FieldInfo, text: string) {
  const input = { ...(c.input ?? {}) }
  const v = parseValue(text, f.type)
  if (v === undefined) delete input[f.name]
  else input[f.name] = v as string | number | boolean
  c.input = Object.keys(input).length ? input : undefined
}

// ---- actions ----
function actionKind(a: RuleAction): 'plan' | 'notify' | 'wait' {
  return a.plan !== undefined ? 'plan' : a.wait !== undefined ? 'wait' : 'notify'
}
function setActionKind(i: number, kind: string) {
  doc.actions[i] = kind === 'plan' ? { plan: '', input: {} } : kind === 'wait' ? { wait: 10 } : { notify: '' }
}
function setActionInput(a: RuleAction, f: FieldInfo, text: string) {
  const input = { ...(a.input ?? {}) }
  const v = parseValue(text, f.type)
  if (v === undefined) delete input[f.name]
  else input[f.name] = v
  a.input = input
}
function fromEvent(a: RuleAction, f: FieldInfo, e: Event) {
  const sel = e.target as HTMLSelectElement
  if (sel.value) a.input = { ...(a.input ?? {}), [f.name]: `$trigger.${sel.value}` }
  sel.value = ''
}

// ---- talking to the server ----
function clean(): RuleDoc {
  const d: RuleDoc = JSON.parse(JSON.stringify(doc))
  d.name = d.name.trim()
  // Saving never reaches the run stage: an edited rule goes back to "leave a
  // proposal" and is confirmed again.
  if (d.stage === 'run') d.stage = 'propose'
  if (d.limits.maxItems === undefined || d.limits.maxItems === loadedMaxChanges) delete d.limits.maxItems
  else if (d.limits.maxItems > d.limits.maxChanges) d.limits.maxItems = d.limits.maxChanges
  if (d.trigger.time === undefined) delete d.trigger.time
  if (!d.trigger.where || Object.keys(d.trigger.where).length === 0) delete d.trigger.where
  d.conditions = d.conditions.map((c) => {
    if (!c.unit) delete c.unit
    if (!c.input) delete c.input
    return c
  })
  return d
}

function fail(err: unknown) {
  issues.value = []
  if (err instanceof ApiError && err.code === 'invalid_rule') {
    issues.value = ((err.details as unknown as { issues?: RuleIssue[] } | undefined)?.issues ?? []).slice(0, 20)
    error.value = issues.value.length ? '' : t('automation.invalid')
    return
  }
  error.value = friendly(err).text
}

// The two blanks every new rule meets first are said here, in the person's
// language and before the server answers with a "$.name: …" path.
function missing(): string {
  if (!doc.name.trim()) return t('automation.wizard.needName')
  if (doc.actions.some((a) => a.notify !== undefined && !a.notify.trim())) return t('automation.wizard.needText')
  return ''
}

async function review() {
  error.value = missing()
  issues.value = []
  if (error.value) return
  busy.value = true
  try {
    dry.value = await api.rules.dryRunDraft(clean())
    step.value = 'confirm'
  } catch (err) {
    fail(err)
  } finally {
    busy.value = false
  }
}

async function save() {
  busy.value = true
  error.value = ''
  try {
    const res = props.stored ? await api.rules.update(props.stored.id, clean()) : await api.rules.create(clean())
    emit('saved', res.rule)
  } catch (err) {
    fail(err)
    step.value = 'edit'
  } finally {
    busy.value = false
  }
}

async function checkSaved() {
  if (!props.stored) return
  busy.value = true
  try {
    savedDry.value = await api.rules.dryRun(props.stored.id)
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    busy.value = false
  }
}

async function remove() {
  if (!props.stored) return
  if (!confirmingDelete.value) {
    confirmingDelete.value = true
    return
  }
  try {
    await api.rules.remove(props.stored.id)
    emit('deleted')
  } catch (err) {
    error.value = friendly(err).text
  }
}

onMounted(async () => {
  // Opening the editor replaced the list, so the focus would be on the page body (F-075).
  void nextTick(() => titleEl.value?.focus())
  if (!props.stored) return
  try {
    runs.value = (await api.rules.runs(props.stored.id)).runs
  } catch {
    runs.value = []
  }
})
</script>
