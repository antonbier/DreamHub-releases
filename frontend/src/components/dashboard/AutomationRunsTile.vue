<!--
  Opt-in tile "Automation runs": what the rules did last (GET /api/v1/rules,
  each rule's last run), newest first, so a rule that fires too often or has
  stopped is noticed without opening AutomationHub.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="failed" class="text-[13px] text-faint"><ErrorText /></p>
  <p v-else-if="rules.length === 0" class="text-[13px] text-faint">
    {{ t('dashboard.runsTile.none') }}
    <RouterLink to="/automation" class="text-accent hover:underline" data-test="runs-none-link">{{ t('dashboard.runsTile.open') }}</RouterLink>
  </p>
  <template v-else>
    <ul v-if="ran.length > 0" class="flex flex-col">
      <li v-for="r in ran.slice(0, 5)" :key="r.id" class="border-b border-line-soft py-1.5 last:border-none">
        <span class="block truncate text-[14px] text-text">{{ r.rule.name }}</span>
        <span class="block truncate text-[12.5px] text-muted">{{ result(r.lastRun!.result) }} · {{ when(r.lastRun!.at) }}</span>
      </li>
    </ul>
    <p v-else class="text-[13px] text-faint">{{ t('dashboard.runsTile.neverRun') }}</p>
    <RouterLink to="/automation" class="mt-2 inline-block text-[13px] text-accent hover:underline">{{ t('dashboard.runsTile.open') }}</RouterLink>
  </template>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import type { StoredRule } from '@/api/types'

const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const rules = ref<StoredRule[]>([])
const loading = ref(true)
const failed = ref(false)

const ran = computed(() => rules.value.filter((r) => r.lastRun).sort((a, b) => b.lastRun!.at.localeCompare(a.lastRun!.at)))
const when = (iso: string) => formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)
const result = (r: string) => (te(`automation.run.${r}`) ? t(`automation.run.${r}`) : r)

onMounted(async () => {
  try {
    rules.value = (await api.rules.list()).rules
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
