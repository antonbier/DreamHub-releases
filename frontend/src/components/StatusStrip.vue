<!--
  Status line under the top bar (DESIGN.md, "Status line": "short items
  with a colored dot, not pills"), shown only when something is wrong. The box clock shows only when it is off,
  the time zone is a setting (docs/SEARCH_PLAN.md, "Status line and the
  dashboard"). Replaces the earlier ad hoc "backend unreachable" banner — the
  same information now lives here as the first dot, consistently with
  everything else on the line.
-->
<template>
  <section
    v-if="show"
    :aria-label="t('statusStrip.label')"
    class="flex min-h-8 shrink-0 items-center gap-x-4 overflow-hidden border-b border-line bg-bg px-4 text-[12.5px] below-sm:flex-wrap below-sm:gap-x-3 below-sm:py-1"
  >
    <span v-if="!status.reachable.value" class="flex items-center gap-1.5 whitespace-nowrap text-warn">
      <span class="h-1.5 w-1.5 rounded-full bg-warn" />
      {{ t('statusStrip.unreachable') }}
    </span>

    <span v-if="boxes.multi && boxes.active && !boxes.active.online" class="flex items-center gap-1.5 text-warn" role="status">
      <span class="h-1.5 w-1.5 rounded-full bg-warn" />
      {{ t('boxes.strip.notAnswering', { name: boxes.active.name }) }}
      <BoxWake :box-id="boxes.active.id" />
    </span>

    <span v-if="admin && status.clockSkew.value !== null && !status.clockOk.value" class="flex items-center gap-1.5 text-warn">
      <span class="h-1.5 w-1.5 rounded-full bg-warn" />
      {{ t('statusStrip.clockOff', { minutes: status.clockSkew.value }) }}
    </span>

    <span v-if="admin && status.issueCount.value > 0" class="flex items-center gap-1.5 text-warn">
      <span class="h-1.5 w-1.5 rounded-full bg-warn" />
      {{ status.issueCount.value === 1 ? t('statusStrip.issueSingular') : t('statusStrip.issuePlural', { count: status.issueCount.value }) }}
    </span>

  </section>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuth } from '@/composables/useAuth'
import { useDeviceStatus } from '@/composables/useDeviceStatus'
import BoxWake from '@/components/BoxWake.vue'
import { useBoxesStore } from '@/stores/boxes'

const { t } = useI18n()
const status = useDeviceStatus()
const boxes = useBoxesStore()
// The clock and hub problems are the admin's to fix (docs/archive/PROFILES_PLAN.md).
const admin = computed(() => useAuth().can('settings.global'))
// The line is there only when it has something to say; "connected" is the
// normal state and takes no row.
const show = computed(
  () =>
    !status.reachable.value ||
    (boxes.multi && !!boxes.active && !boxes.active.online) ||
    (admin.value && ((status.clockSkew.value !== null && !status.clockOk.value) || status.issueCount.value > 0)),
)
onMounted(status.checkClock)
</script>
