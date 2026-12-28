<!--
  Start page tile "Week plan": seven days, each with its number of timers
  (GET /api/v1/timers), a day with a likely tuner clash marked (the per-timer
  estimate; the box has the final word). Days are the display zone's calendar
  days (PRINCIPLES.md). A day opens the timers. Shows only.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <p v-else-if="failed" class="text-[13px] text-faint">{{ t('dashboard.timersTile.unavailable') }}</p>
  <RouterLink v-else to="/timers" class="grid grid-cols-7 gap-1.5 below-sm:grid-cols-4" data-test="week-plan">
    <span v-for="d in days" :key="d.key" class="rounded-sm border px-2 py-1.5" :class="d.clash ? 'border-warn' : 'border-line-soft'" :data-day="d.key">
      <span class="block text-[13px] font-semibold text-text">{{ d.label }}</span>
      <span class="block text-[12.5px]" :class="d.count ? 'text-muted' : 'text-faint'">{{ d.count ? t('dashboard.weekPlan.timers', { n: d.count }, d.count) : '–' }}</span>
      <span v-if="d.clash" class="block text-[12px] text-warn">{{ t('dashboard.weekPlan.clash') }}</span>
    </span>
  </RouterLink>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { formatMoment } from '@/lib/format'
import type { Timer } from '@/api/types'

const DAYS = 7
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const timers = ref<Timer[]>([])
const loading = ref(true)
const failed = ref(false)

// The calendar day of a Unix time in the display zone, as a sortable key.
const dayKey = (unix: number) => new Intl.DateTimeFormat('en-CA', { timeZone: timeZone.value ?? undefined }).format(new Date(unix * 1000))

const days = computed(() => {
  const now = Date.now()
  return Array.from({ length: DAYS }, (_, i) => {
    const at = now + i * 86_400_000
    const key = dayKey(at / 1000)
    const mine = timers.value.filter((x) => !x.disabled && dayKey(x.begin) === key)
    return {
      key,
      label: i === 0 ? t('dashboard.weekPlan.today') : formatMoment(at, 'dayChip', locale.value, timeZone.value),
      count: mine.length,
      clash: mine.some((x) => x.conflict),
    }
  })
})

onMounted(async () => {
  try {
    timers.value = (await api.timers()).timers
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
})
</script>
