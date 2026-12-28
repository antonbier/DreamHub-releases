<!--
  A declarative extension in plain lists (hosts, secrets, what is read, what
  can be sent, what is received) - never as JSON. Used by the create/change
  plan, the remove plan and the manage screen. Every text that comes from the
  manifest (names, titles, notify texts, paths) is printed as plain text.
-->
<template>
  <div class="flex flex-col gap-2 text-[13px]" data-test="decl-summary">
    <p v-if="summary.description" class="text-muted">{{ summary.description }}</p>

    <section>
      <h4 class="font-semibold text-text">{{ t('extensions.plan.hosts') }}</h4>
      <ul class="list-disc ps-5 text-text" data-test="hosts">
        <li v-for="h in summary.hosts" :key="h" :class="{ 'font-semibold': highlightHosts.includes(h) }">{{ h }}</li>
      </ul>
      <p v-if="summary.internet" class="text-warn">{{ t('extensions.plan.internet') }}</p>
      <p v-if="summary.selfSigned" class="text-warn">{{ t('extensions.plan.selfSigned') }}</p>
    </section>

    <section v-if="summary.secrets.length > 0">
      <h4 class="font-semibold text-text">{{ t('extensions.plan.secrets') }}</h4>
      <ul class="list-disc ps-5 text-text" data-test="secrets">
        <li v-for="s in summary.secrets" :key="s">{{ s }}</li>
      </ul>
    </section>

    <section v-if="summary.sources.length > 0">
      <h4 class="font-semibold text-text">{{ t('extensions.plan.sources') }}</h4>
      <ul class="list-disc ps-5 text-text" data-test="sources">
        <li v-for="s in summary.sources" :key="s.id">
          <template v-if="s.kind === 'http'">{{ t('extensions.plan.sourceHttp', { id: s.id, method: s.method, where: (s.host ?? '') + (s.path ?? ''), every: s.every }) }}</template>
          <template v-else>{{ t('extensions.plan.sourceCapability', { id: s.id, capability: s.capability, every: s.every }) }}</template>
        </li>
      </ul>
    </section>

    <section v-if="summary.actions.length > 0">
      <h4 class="font-semibold text-text">{{ t('extensions.plan.actions') }}</h4>
      <ul class="flex flex-col gap-1 ps-5 text-text" data-test="actions">
        <li v-for="a in summary.actions" :key="a.id" class="list-disc">
          <span :class="{ 'font-semibold': highlightActions.includes(a.id) }">{{ a.title }}</span>
          <span class="text-muted"> — {{ t('extensions.plan.needs', { perm: a.permission === 'system' ? t('extensions.plan.perm.system') : t('extensions.plan.perm.control') }) }}</span>
          <ul class="list-[circle] ps-5 text-muted">
            <li v-for="(st, i) in a.steps" :key="i">{{ stepText(st) }}</li>
          </ul>
        </li>
      </ul>
    </section>

    <section v-if="summary.events.length > 0">
      <h4 class="font-semibold text-text">{{ t('extensions.plan.events') }}</h4>
      <ul class="list-disc ps-5 text-text" data-test="events">
        <li v-for="e in summary.events" :key="e.id">{{ eventLine(e) }}</li>
      </ul>
    </section>

    <p v-if="summary.webhook" class="text-text" data-test="webhook">{{ t('extensions.plan.webhook', { event: summary.webhook.event }) }}</p>
    <p v-if="summary.widgets > 0" class="text-muted">{{ t('extensions.plan.widgets', { n: summary.widgets }, summary.widgets) }}</p>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { stepLine } from '@/lib/extensionSteps'
import type { DeclSummary } from '@/api/types'

withDefaults(defineProps<{ summary: DeclSummary; highlightHosts?: string[]; highlightActions?: string[] }>(), {
  highlightHosts: () => [],
  highlightActions: () => [],
})
const { t } = useI18n()
// The event and when it fires: a value it must become, or a level it must cross.
const eventLine = (e: DeclSummary['events'][number]) =>
  e.when === 'above' || e.when === 'below'
    ? t(`extensions.plan.event_${e.when}`, { id: e.id, source: e.source, field: e.field, value: e.value as number })
    : e.when === 'becomes'
      ? t('extensions.plan.event_becomes', { id: e.id, source: e.source, field: e.field, value: String(e.value) })
      : t('extensions.plan.event', { id: e.id, source: e.source, field: e.field })
const stepText = (st: DeclSummary['actions'][number]['steps'][number]) => stepLine(st, (k, p) => t(k, p ?? {}))
</script>
