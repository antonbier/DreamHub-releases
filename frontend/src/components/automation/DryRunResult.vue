<!--
  What a dry run found (RULES_PLAN.md, "Dry run"): which recent events would
  start the rule, whether the conditions hold now, what each action would
  plan, which limits it would hit. Nothing was applied. Values from the box
  (names, channels, what a read returned) are plain text.
-->
<template>
  <section class="rounded-sm border border-line bg-tile p-4" :aria-label="t('automation.dry.title')">
    <h3 class="text-[14.5px] font-semibold text-text">{{ t('automation.dry.title') }}</h3>
    <p class="mt-1 text-[12.5px] text-faint">{{ t('automation.dry.nothingApplied') }}</p>

    <template v-if="result.invalid?.length">
      <p class="mt-3 text-[13px] text-warn" role="alert">{{ t('automation.dry.invalid') }}</p>
      <ul class="mt-1 list-disc ps-5 text-[13px] text-warn">
        <li v-for="(i, n) in result.invalid" :key="n">{{ i.path }}: {{ i.message }}</li>
      </ul>
    </template>

    <template v-else>
      <p class="mt-3 text-[14px] font-semibold" :class="result.wouldTrigger ? 'text-text' : 'text-muted'" data-test="verdict">
        {{ verdict }}
      </p>

      <div v-if="result.next?.length" class="mt-2 text-[13px] text-muted">
        {{ t('automation.dry.next') }}
        <ul class="mt-0.5 list-disc ps-5">
          <li v-for="n in result.next" :key="n">{{ when(n) }}</li>
        </ul>
      </div>

      <div v-if="result.events?.length" class="mt-2">
        <p class="text-[13px] text-muted">{{ t('automation.dry.events', { matched: result.matched, total: result.events.length }) }}</p>
        <ul class="mt-1 flex flex-col gap-1 text-[13px]">
          <li v-for="(e, i) in result.events" :key="i" class="flex flex-wrap gap-x-2">
            <span :class="e.matched ? 'text-text' : 'text-faint'">{{ e.matched ? '✓' : '–' }} {{ when(e.at) }}</span>
            <span class="min-w-0 break-words text-muted">{{ params(e.params) }}</span>
          </li>
        </ul>
      </div>

      <div v-if="result.conditions?.length" class="mt-3">
        <p class="text-[13px] text-muted">{{ t('automation.dry.conditions') }}</p>
        <ul class="mt-1 flex flex-col gap-1 text-[13px]">
          <li v-for="c in result.conditions" :key="c.index">
            <span :class="c.holds ? 'text-text' : 'text-warn'">{{ c.holds ? t('automation.dry.holds') : t('automation.dry.fails') }}</span>
            · {{ label(c.read, c.read) }} · {{ fieldName(c.field) }}
            <span v-if="c.seen !== undefined" class="text-muted"> ({{ t('automation.dry.seen', { value: show(c.seen) }) }})</span>
            <span v-if="c.note" class="text-faint"> — {{ c.note }}</span>
          </li>
        </ul>
      </div>

      <div v-for="(p, i) in planned" :key="i" class="mt-3 border-t border-line-soft pt-2">
        <p v-if="p.at" class="text-[12.5px] text-faint">{{ when(p.at) }}</p>
        <p v-if="p.planned.problem" class="text-[13px] text-warn">{{ p.planned.problem }}</p>
        <ul class="flex flex-col gap-1 text-[13px]">
          <li v-for="pl in p.planned.plans ?? []" :key="'p' + pl.index">
            <span class="font-semibold">{{ label(pl.capability, pl.capability) }}</span>
            <span v-if="pl.error === 'nothing_to_do'" class="text-muted"> — {{ t('automation.dry.nothingToDo') }}</span>
            <span v-else-if="pl.error" class="text-warn"> — {{ t('automation.dry.refused', { code: pl.error }) }}</span>
            <span v-else class="text-muted"> — {{ t('automation.dry.changes', { count: pl.changes }) }}</span>
          </li>
          <li v-for="n in p.planned.notices ?? []" :key="'n' + n.index" class="text-muted">{{ t('automation.dry.notice', { text: n.text }) }}</li>
          <li v-for="(w, k) in p.planned.waits ?? []" :key="'w' + k" class="text-muted">{{ t('automation.dry.wait', { seconds: w }) }}</li>
          <li v-for="(l, k) in p.planned.limits ?? []" :key="'l' + k" class="text-warn">{{ l }}</li>
        </ul>
      </div>
      <ul v-if="result.limits?.length" class="mt-2 flex flex-col gap-1 text-[13px] text-warn">
        <li v-for="(l, k) in result.limits" :key="k">{{ l }}</li>
      </ul>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DryRunPlanned, RuleDryRun } from '@/api/types'
import { formatMoment } from '@/lib/format'
import { fieldLabeller } from '@/lib/rules'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'

const props = defineProps<{ result: RuleDryRun }>()
const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()

function label(id: string, fallback: string): string {
  return te(`automation.capability.${id}`) ? t(`automation.capability.${id}`) : fallback
}
function when(iso: string): string {
  return formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)
}
const fieldName = fieldLabeller((k) => t(k), (k) => te(k))
// A number a read returned (87.11196289063992) is shown the way a person
// would say it, in their language.
function show(v: unknown): string {
  if (typeof v === 'number') return new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1 }).format(v)
  if (typeof v === 'boolean') return t(v ? 'proposals.yes' : 'proposals.no')
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}
function params(p: Record<string, unknown>): string {
  return Object.entries(p)
    .map(([k, v]) => `${fieldName(k)}: ${show(v)}`)
    .join(' · ')
}

const planned = computed(() => {
  const out: { at?: string; planned: DryRunPlanned }[] = []
  if (props.result.planned) out.push({ planned: props.result.planned })
  for (const e of props.result.events ?? []) if (e.planned) out.push({ at: e.at, planned: e.planned })
  return out
})

const verdict = computed(() => {
  const r = props.result
  if (r.wouldTrigger) return t('automation.dry.wouldTrigger')
  if (r.next?.length) return t('automation.dry.conditionsNotNow')
  if (!r.events?.length) return t('automation.dry.noEvents')
  if (r.matched === 0) return t('automation.dry.noMatch')
  return t('automation.dry.conditionsNotNow')
})
</script>
