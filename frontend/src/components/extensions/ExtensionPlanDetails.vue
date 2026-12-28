<!--
  What an extension plan changes, in plain words and lists: the create/change
  plan (hosts, secrets, what is read, what can be sent), the widened reach of
  a change, pause/resume, remove, secrets, the webhook, and the exact steps of
  a pressed action (extension.http|wol|wait|notify). Nothing from a manifest
  is rendered as markup.
-->
<template>
  <div class="flex flex-col gap-3" data-test="extension-plan">
    <template v-for="(c, i) in changes" :key="i">
      <div v-if="c.type === 'extension.add'" data-test="plan-add">
        <p class="mb-1 font-semibold">{{ t('extensions.plan.add', { name: summaryOf(c.after).name }) }}</p>
        <DeclSummaryList :summary="summaryOf(c.after)" />
      </div>

      <div v-else-if="c.type === 'extension.change'" data-test="plan-change">
        <p class="mb-1 font-semibold">{{ t('extensions.plan.change', { name: summaryOf(c.after).name }) }}</p>
        <DeclSummaryList :summary="summaryOf(c.after)" :highlight-hosts="reach.hosts ?? []" :highlight-actions="[...(reach.actions ?? []), ...(reach.changedActions ?? [])]" />
      </div>

      <div v-else-if="c.type === 'extension.reach'" class="rounded-sm border border-warn px-3 py-2" data-test="plan-reach">
        <p class="font-semibold text-warn">{{ t('extensions.plan.widens') }}</p>
        <ul class="list-disc ps-5">
          <li v-for="h in reachOf(c.after).hosts ?? []" :key="'h' + h">{{ t('extensions.plan.newHost', { host: h }) }}</li>
          <li v-for="s in reachOf(c.after).secrets ?? []" :key="'s' + s">{{ t('extensions.plan.newSecret', { name: s }) }}</li>
          <li v-for="a in reachOf(c.after).actions ?? []" :key="'a' + a">{{ t('extensions.plan.newAction', { id: a }) }}</li>
          <li v-for="a in reachOf(c.after).changedActions ?? []" :key="'c' + a">{{ t('extensions.plan.changedAction', { id: a }) }}</li>
          <li v-for="e in reachOf(c.after).changedEvents ?? []" :key="'e' + e" data-test="reach-event">{{ t('extensions.plan.changedEvent', { id: e }) }}</li>
          <li v-if="reachOf(c.after).internet">{{ t('extensions.plan.internet') }}</li>
          <li v-if="reachOf(c.after).selfSigned">{{ t('extensions.plan.selfSigned') }}</li>
          <li v-if="reachOf(c.after).webhook">{{ t('extensions.plan.newWebhook') }}</li>
        </ul>
      </div>

      <div v-else-if="c.type === 'extension.remove'" data-test="plan-remove">
        <p class="mb-1 font-semibold">{{ t('extensions.plan.remove', { name: summaryOf(c.before).name }) }}</p>
        <p class="text-muted">{{ t('extensions.plan.removeNote') }}</p>
        <DeclSummaryList class="mt-1" :summary="summaryOf(c.before)" />
      </div>

      <p v-else-if="c.type === 'extension.enabled'" data-test="plan-enabled">
        {{ t(after(c).enabled ? 'extensions.plan.resume' : 'extensions.plan.pause', { name: after(c).name }) }}
      </p>

      <p v-else-if="c.type === 'extension.secret'" data-test="plan-secret">
        {{ t(after(c).clear ? 'extensions.plan.secretClear' : 'extensions.plan.secretSet', { name: after(c).secret }) }}
      </p>

      <p v-else-if="c.type === 'extension.webhook'" data-test="plan-webhook">
        {{ t(after(c).rotate ? 'extensions.plan.webhookRotate' : 'extensions.plan.webhookCreate', { event: after(c).event }) }}
      </p>

      <p v-else-if="isStep(c.type)" data-test="plan-step" class="flex flex-col">
        <span>{{ t('extensions.plan.stepNo', { n: after(c).step }) }}: {{ stepLine(stepOf(c), (k, p) => t(k, p ?? {})) }}</span>
        <span v-for="(v, k) in (after(c).headers as Record<string, string> | undefined) ?? {}" :key="k" class="ps-4 text-muted">{{ k }}: {{ v }}</span>
        <span v-if="after(c).body" class="ps-4 text-muted">{{ after(c).body }}</span>
      </p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import DeclSummaryList from '@/components/extensions/DeclSummaryList.vue'
import { stepLine, type StepLike } from '@/lib/extensionSteps'
import type { DeclReach, DeclSummary, PlanChange } from '@/api/types'

const props = defineProps<{ changes: PlanChange[] }>()
const { t } = useI18n()

const summaryOf = (v: unknown) => v as DeclSummary
const reachOf = (v: unknown) => (v ?? {}) as DeclReach
const after = (c: PlanChange) => (c.after ?? {}) as Record<string, any> // eslint-disable-line @typescript-eslint/no-explicit-any
const isStep = (type: string) => ['extension.http', 'extension.wol', 'extension.wait', 'extension.notify'].includes(type)
const stepOf = (c: PlanChange): StepLike => ({ ...(after(c) as StepLike), kind: c.type.slice('extension.'.length) })

const reach = computed(() => {
  const r = props.changes.find((c) => c.type === 'extension.reach')
  return r ? reachOf(r.after) : {}
})
</script>
