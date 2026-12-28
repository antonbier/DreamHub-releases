<!--
  The confirmation of a rule (RULES_PLAN.md, "UI"): the rule in plain words,
  what it can touch, its limits and the dry run. Shared by the rule editor's
  second step and the Proposals tab, where a person confirms a rule an
  assistant wrote. Every text in the rule (name, notify texts, values) is
  plain text, whoever wrote it. The buttons belong to the parent.
-->
<template>
  <div class="gap-4" :class="sideBySide ? 'grid grid-cols-2 items-start below-md:grid-cols-1' : 'flex flex-col'">
    <div class="rounded-sm border border-line bg-tile p-4">
      <p class="text-[12px] text-faint">{{ t('automation.confirm.eyebrow') }}</p>
      <h3 class="mt-1 text-[16px] font-semibold">{{ rule.name }}</h3>
      <ul class="mt-2 flex flex-col gap-0.5 text-[14px] text-text" data-test="sentence">
        <li v-for="(l, i) in sentence" :key="i">{{ l }}</li>
      </ul>
      <p class="mt-3 text-[13px] text-muted">
        {{ touchList.length ? t('automation.confirm.touches', { what: touchList.join(', ') }) : t('automation.confirm.touchesNothing') }}
      </p>
      <p class="mt-1 text-[13px] text-muted">
        {{ prepares ? t('automation.confirm.limits', { runs: t('automation.confirm.limitsRuns', { n: rule.limits.perDay }), changes: t('automation.confirm.limitsChanges', { n: rule.limits.maxChanges }) }) : t('automation.confirm.limitsRunsOnly', { runs: t('automation.confirm.limitsRuns', { n: rule.limits.perDay }) }) }}
      </p>
      <p class="mt-1 text-[13px] text-muted">{{ t('automation.confirm.noAi') }}</p>
    </div>
    <DryRunResult v-if="dry" :result="dry" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import DryRunResult from '@/components/automation/DryRunResult.vue'
import { fieldLabeller, ruleSentence, touches } from '@/lib/rules'
import type { RuleCapability, RuleDoc, RuleDryRun } from '@/api/types'

const props = defineProps<{ rule: RuleDoc; catalog: RuleCapability[]; dry: RuleDryRun | null; sideBySide?: boolean }>()

const { t, te, locale } = useI18n()

function capLabel(id: string, fallback: string): string {
  return te(`automation.capability.${id}`) ? t(`automation.capability.${id}`) : fallback
}
const fieldName = fieldLabeller((k) => t(k), (k) => te(k))
const sentence = computed(() => ruleSentence(props.rule, props.catalog, (k, p) => t(k, p ?? {}), locale.value, capLabel, fieldName))
// a rule that only tells has nothing to limit per run
const prepares = computed(() => props.rule.actions.some((a) => a.plan))
const touchList = computed(() => touches(props.rule, props.catalog, capLabel))
</script>
