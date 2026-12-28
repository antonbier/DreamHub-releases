<!--
  GuideHub's "Tonight": everything that starts in the evening's prime
  slot (PRIME_FROM–PRIME_TO in the display time zone, i.e. the 20:15
  slot and what starts around it) on the bouquet's channels, as poster
  cards with what enrichment knows — the "what do I watch tonight" view.
  A day picker looks ahead a week. Cards open the shared details dialog.
-->
<template>
  <div>
    <div class="flex flex-wrap items-center gap-3">
      <DayPicker v-model="day" />
      <span class="text-[13px] text-muted">{{ slotLabel }}</span>
    </div>

    <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="loadFailed" class="mt-5 text-[14px] text-muted"><ErrorText /></p>
    <p v-else-if="shown.length === 0 && over" class="mt-5 text-[14px] text-muted">
      {{ t('guide.tonightOver') }}
      <button type="button" class="ms-1 text-accent hover:underline" @click="day = 1">{{ t('guide.showTomorrow') }}</button>
    </p>
    <p v-else-if="shown.length === 0" class="mt-5 text-[14px] text-muted">{{ filterActive ? t('guide.filteredEmpty') : t('guide.tonightEmpty') }}</p>
    <ul v-else class="mt-4 grid grid-cols-3 gap-3 below-lg:grid-cols-2 below-md:grid-cols-1">
      <li v-for="e in shown" :key="e.serviceReference + e.start">
        <ProgrammeCard
          :title="e.title"
          :service-name="e.serviceName"
          :service-reference="e.serviceReference"
          :start="e.start"
          :duration="e.duration"
          :time="clock(e.start)"
          :now="nowSec"
          :info="enrich.info(e.title)"
          :in-library="e.inLibrary"
          :has-timer="!!timerCovers(props.timers, e)"
          @open="$emit('select', e)"
        >
          {{ e.description }}
        </ProgrammeCard>
        <div v-if="enrich.info(e.title)" class="mt-1 flex justify-end">
          <LibraryRememberButton v-bind="remember(enrich.info(e.title)!)" source="guide" />
        </div>
      </li>
    </ul>
  </div>
</template>

<script setup lang="ts">
import { formatMoment } from '@/lib/format'
import ErrorText from '@/components/ErrorText.vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import DayPicker from './DayPicker.vue'
import LibraryRememberButton from '@/components/library/LibraryRememberButton.vue'
import { rememberProps as remember } from '@/lib/libraryLinks'
import ProgrammeCard from '@/components/programme/ProgrammeCard.vue'
import { useEnrichStore } from '@/stores/enrich'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { zonedUnix } from '@/lib/zonedTime'
import { useNow } from '@/composables/useNow'
import { timerCovers } from '@/lib/timerCovers'
import type { EPGEvent, Timer } from '@/api/types'

// The prime slot: programmes starting from 19:55 up to 21:30.
const PRIME_FROM: [number, number] = [19, 55]
const PRIME_TO: [number, number] = [21, 30]

// `timers` is the guide page's own list (read on opening, refreshed after a timer is created), so a card and the details dialog agree.
const props = defineProps<{ bouquet: string; filterActive: boolean; passes: (e: EPGEvent) => boolean; timers: Timer[] }>()
defineEmits<{ select: [e: EPGEvent] }>()

const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const enrich = useEnrichStore()

const day = ref(0)
const events = ref<EPGEvent[]>([])
const loading = ref(true)
const loadFailed = ref(false)
// The clock keeps moving while the page is open: a programme that ends leaves
// the list, one that starts gets its live badge, and a new day moves the slot (W09).
const { now: nowMs, tick: refreshNow } = useNow()
const nowSec = computed(() => nowMs.value / 1000)
const today = computed(() => new Intl.DateTimeFormat('en-CA', { timeZone: timeZone.value }).format(nowMs.value))

function clock(s: number) {
  return formatMoment(s * 1000, 'time', locale.value, timeZone.value)
}
const from = computed(() => (today.value, zonedUnix(timeZone.value, day.value, ...PRIME_FROM)))
const to = computed(() => (today.value, zonedUnix(timeZone.value, day.value, ...PRIME_TO)))
const slotLabel = computed(() => t('guide.primeSlot', { from: clock(from.value), to: clock(to.value) }))

// What starts in the slot — the grid also returns what started before and
// runs into it. Today, what is over already is left out. Long programmes
// first within the same start: a 90-minute film before the 5-minute news
// flash that starts with it.
const shown = computed(() =>
  events.value
    .filter((e) => e.start >= from.value && e.start <= to.value)
    .filter((e) => day.value !== 0 || e.start + e.duration > nowSec.value)
    .filter((e) => e.duration >= 15 * 60 && props.passes(e))
    .sort((a, b) => a.start - b.start || b.duration - a.duration),
)
// Today's slot is over: everything in it has ended.
const over = computed(() => day.value === 0 && nowSec.value > to.value && events.value.some((e) => e.start >= from.value && e.start <= to.value))

let token = 0
async function load() {
  if (!props.bouquet) return
  const mine = ++token
  loading.value = true
  refreshNow()
  try {
    const res = await api.guide.grid(props.bouquet, from.value, to.value)
    if (mine !== token) return
    events.value = res.channels.flatMap((c) => c.events)
    loadFailed.value = false
  } catch {
    if (mine === token) loadFailed.value = true
  } finally {
    if (mine === token) loading.value = false
  }
}
watch([() => props.bouquet, from], load, { immediate: true })
</script>
