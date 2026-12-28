<!--
  The confirmation for the run stage (docs/assistant/RULES_PLAN.md, "Built
  R4"). A rule that runs on its own is the one place DreamHub changes the box
  without a person looking at that moment, so the person looks first, at the
  whole envelope: what the rule may do, which capabilities it may use and what
  each may change, how often, and what stops it. The button sends back the
  hash of exactly what is shown; if the rule or anything it uses changed in
  the meantime the server refuses and this view loads again. Plain text only,
  whoever wrote the rule.
-->
<template>
  <section class="mt-4 flex flex-col gap-4" :aria-label="t('automation.envelope.title')">
    <p v-if="loading" class="text-[13px] text-muted">{{ t('common.loading') }}</p>
    <template v-else-if="view">
      <div class="rounded-sm border border-line bg-tile p-4">
        <p class="text-[14.5px] font-semibold text-text">{{ t('automation.envelope.eyebrow') }}</p>
        <h3 class="mt-2 text-[16px] font-semibold">{{ rule.name }}</h3>
        <p class="mt-0.5 text-[12.5px] text-faint" data-test="env-number">{{ t('automation.number', { id: ruleId }) }}</p>
        <p class="mt-1 text-[12.5px] text-faint">{{ t('automation.envelope.savedVersion') }}</p>
        <ul class="mt-2 flex flex-col gap-0.5 text-[14px] text-text" data-test="env-sentence">
          <li v-for="(l, i) in sentence" :key="i">{{ l }}</li>
        </ul>
      </div>

      <ul v-if="view.issues.length" class="list-disc ps-5 text-[13px] text-warn" role="alert" data-test="env-issues">
        <li>{{ t('automation.envelope.cannot') }}</li>
        <li v-for="(i, n) in view.issues" :key="n">{{ i.path }}: {{ i.message }}</li>
      </ul>

      <template v-else>
        <div class="rounded-sm border border-line p-4" data-test="env-caps">
          <h4 class="text-[14px] font-semibold">{{ t('automation.envelope.mayDo') }}</h4>
          <ul class="mt-2 flex flex-col gap-2 text-[13.5px]">
            <li v-for="c in env.capabilities" :key="c.id">
              <b>{{ capLabel(c.id, c.title) }}</b>
              <span v-if="c.extension" class="text-muted"> — {{ t('automation.envelope.ofExtension', { name: c.extension }) }}</span>
              <div class="text-muted">{{ t('automation.envelope.mayChange', { what: c.types.map(typeLabel).join(', ') }) }}</div>
            </li>
          </ul>
          <p class="mt-3 text-[13px] text-muted">{{ t('automation.envelope.nothingElse') }}</p>
        </div>

        <div class="rounded-sm border border-line p-4" data-test="env-bounds">
          <h4 class="text-[14px] font-semibold">{{ t('automation.envelope.bounds') }}</h4>
          <ul class="mt-2 list-disc ps-5 text-[13.5px] text-text">
            <li>{{ t('automation.envelope.perDay', { n: env.ceilings.perDay }) }}</li>
            <li>{{ t('automation.envelope.perHour', { n: env.ceilings.perHour }) }}</li>
            <li>{{ t('automation.envelope.interval', { minutes: Math.round(env.ceilings.minIntervalSeconds / 60) }) }}</li>
            <li>{{ t('automation.envelope.perRun', { changes: env.ceilings.maxChanges, items: env.ceilings.maxItems }, env.ceilings.maxChanges) }}</li>
            <li v-if="hasExtension">{{ t('automation.envelope.extension', { hour: env.ceilings.extensionPerHour, day: env.ceilings.extensionPerDay }) }}</li>
          </ul>
        </div>

        <div class="rounded-sm border border-line p-4" data-test="env-stops">
          <h4 class="text-[14px] font-semibold">{{ t('automation.envelope.stops') }}</h4>
          <ul class="mt-2 list-disc ps-5 text-[13.5px] text-text">
            <li>{{ t('automation.envelope.stopFailure') }}</li>
            <li>{{ t('automation.envelope.stopLimit') }}</li>
            <li>{{ t('automation.envelope.stopBusy') }}</li>
            <li>{{ t('automation.envelope.stopOutside') }}</li>
            <li>{{ t('automation.envelope.stopEdit') }}</li>
          </ul>
          <p class="mt-3 text-[13px] text-muted">{{ t('automation.envelope.logged') }}</p>
        </div>

        <p v-if="!view.runEnabled" class="rounded-sm border border-line-soft bg-bg p-3 text-[13px] text-text" data-test="env-switch-off" role="status">
          {{ t('automation.envelope.switchOff') }}
        </p>

        <p v-if="view.confirmed" class="text-[13.5px] font-semibold text-text" data-test="env-confirmed" role="status">{{ t('automation.envelope.confirmed') }}</p>
        <div v-else class="flex flex-col gap-3">
          <label class="flex items-start gap-2 text-[13.5px]">
            <input v-model="understood" type="checkbox" class="mt-1" data-test="env-understood" />
            <span>{{ t('automation.envelope.understood') }}</span>
          </label>
          <div>
            <label class="block text-[12.5px] text-muted" for="env-pin">{{ t('automation.envelope.pin') }}</label>
            <input id="env-pin" v-model="pin" type="password" inputmode="numeric" autocomplete="off" class="mt-1 w-40 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
          </div>
        </div>
      </template>

      <p v-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>
      <div class="flex flex-wrap gap-3">
        <button v-if="!view.confirmed && !view.issues.length" type="button" class="btn-primary" :disabled="busy || !understood" data-test="env-confirm" @click="confirm">
          {{ busy ? t('common.loading') : t('automation.envelope.confirm') }}
        </button>
        <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="busy" @click="emit('cancel')">{{ t('automation.envelope.close') }}</button>
      </div>
    </template>
    <p v-else-if="error" class="text-[13px] text-warn" role="alert">{{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { fieldLabeller, ruleSentence } from '@/lib/rules'
import type { RuleCapability, RuleDoc, RuleEnvelope, StoredRule } from '@/api/types'

const props = defineProps<{ ruleId: number; catalog: RuleCapability[] }>()
const emit = defineEmits<{ confirmed: [rule: StoredRule]; cancel: [] }>()

const { t, te, locale } = useI18n()
const { friendly } = useFriendlyError()

const view = ref<RuleEnvelope | null>(null)
const loading = ref(true)
const busy = ref(false)
const error = ref('')
const understood = ref(false)
const pin = ref('')

const env = computed(() => view.value!.envelope)
const rule = computed<RuleDoc>(() => env.value.rule)
const hasExtension = computed(() => env.value.capabilities.some((c) => c.extension))

function capLabel(id: string, fallback: string): string {
  return te(`automation.capability.${id}`) ? t(`automation.capability.${id}`) : fallback
}
function typeLabel(type: string): string {
  return te(`automation.envelope.type.${type.replace(/\./g, '_')}`) ? t(`automation.envelope.type.${type.replace(/\./g, '_')}`) : type
}
const fieldName = fieldLabeller((k) => t(k), (k) => te(k))
const sentence = computed(() => ruleSentence(rule.value, props.catalog, (k, p) => t(k, p ?? {}), locale.value, capLabel, fieldName))

async function load() {
  loading.value = true
  try {
    const res = await api.rules.envelope(props.ruleId)
    view.value = { ...res, issues: res.issues ?? [] }
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    loading.value = false
  }
}

async function confirm() {
  if (!view.value) return
  busy.value = true
  error.value = ''
  try {
    const res = await api.rules.confirmRun(props.ruleId, view.value.hash, pin.value || undefined)
    pin.value = ''
    emit('confirmed', res.rule)
  } catch (err) {
    pin.value = ''
    if (err instanceof ApiError && err.code === 'envelope_changed') {
      // What was shown is no longer what the rule is: look again.
      understood.value = false
      await load()
      error.value = t('automation.envelope.changed')
    } else {
      error.value = friendly(err).text
    }
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
