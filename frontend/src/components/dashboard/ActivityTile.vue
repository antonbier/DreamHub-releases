<!--
  Start page tile "Proposals & log": the waiting proposals, the last runs of the
  rules and the change log's newest lines — three tiles before, one under a
  heading each. A part is shown only to whoever may see it.
-->
<template>
  <div class="flex flex-col gap-4">
    <section v-if="can('discovery')">
      <h3 class="mb-1 text-[13px] font-semibold text-muted">{{ t('dashboard.activity.proposals') }}</h3>
      <InboxTile />
    </section>
    <section v-if="can('automation.manage')">
      <h3 class="mb-1 text-[13px] font-semibold text-muted">{{ t('dashboard.activity.runs') }}</h3>
      <AutomationRunsTile />
    </section>
    <section v-if="can('settings.global')">
      <h3 class="mb-1 text-[13px] font-semibold text-muted">{{ t('dashboard.activity.changes') }}</h3>
      <ChangesTile />
    </section>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useAuth } from '@/composables/useAuth'
import AutomationRunsTile from './AutomationRunsTile.vue'
import ChangesTile from './ChangesTile.vue'
import InboxTile from './InboxTile.vue'

const { t } = useI18n()
const { can } = useAuth()
</script>
