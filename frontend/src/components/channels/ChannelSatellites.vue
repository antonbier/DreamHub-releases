<!--
  The satellites of the box (docs/PLAN_CHANNEL_LIST.md, B11): satellites.xml
  read only. The satellites the box's services sit on come first, the
  transponders of one are read when it is opened, and the count of services
  links to the channel finder, narrowed to that satellite. Transponders are
  not edited here (owner's decision, 2026-11-29).
-->
<template>
  <div>
    <p class="text-[13.5px] text-muted">{{ t('channels.satellites.explain') }}</p>
    <p v-if="loading" class="mt-3 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="mt-3 text-[14px] text-muted"><ErrorText /></p>
    <p v-else-if="!found && rows.length === 0" class="mt-3 text-[14px] text-muted" data-test="satellites-none">{{ t('channels.satellites.noFile') }}</p>
    <template v-else>
      <p v-if="source" class="mt-1 text-[12.5px] text-faint">{{ t('channels.satellites.source', { path: source }) }}</p>
      <p v-else class="mt-1 text-[12.5px] text-warn">{{ t('channels.satellites.noFile') }}</p>

      <label class="mt-3 block">
        <span class="sr-only">{{ t('channels.satellites.search') }}</span>
        <input v-model="query" type="search" :placeholder="t('channels.satellites.search')" class="w-full rounded-sm border border-line bg-field px-3 py-2 text-[15px] text-text" />
      </label>

      <template v-for="group in groups" :key="group.id">
        <h2 v-if="group.rows.length" class="mt-4 text-[13px] font-semibold uppercase tracking-wide text-muted">
          {{ t(`channels.satellites.${group.id}`, { n: group.rows.length }, group.rows.length) }}
        </h2>
        <ul class="mt-1 flex flex-col">
          <li v-for="s in group.rows" :key="s.key" class="border-b border-line-soft last:border-none" data-test="satellite">
            <div class="flex min-h-[48px] items-center gap-3 py-2">
              <button
                type="button"
                class="min-w-0 flex-1 text-start"
                :aria-expanded="open === s.key"
                :aria-controls="`sat-${s.key}`"
                @click="toggle(s)"
              >
                <span class="block truncate text-[14.5px] text-text">{{ label(s.key, s.name) }}</span>
                <span class="block text-[12.5px] text-muted">
                  {{ position(s.key) }} · {{ t('channels.satellites.transponders', { n: s.transponders }, s.transponders) }}
                </span>
              </button>
              <RouterLink
                v-if="s.services > 0"
                :to="{ path: '/channels', query: { tab: 'find', satellite: s.key } }"
                class="shrink-0 rounded-sm px-2.5 py-1.5 text-[13px] text-accent hover:bg-tile-2"
                data-test="satellite-services"
              >
                {{ t('channels.satellites.services', { n: s.services }, s.services) }}
              </RouterLink>
              <span v-else class="shrink-0 text-[12.5px] text-faint">{{ t('channels.satellites.noServices') }}</span>
            </div>
            <div v-if="open === s.key" :id="`sat-${s.key}`" class="pb-3">
              <p v-if="detailLoading" class="text-[13px] text-muted">{{ t('common.loading') }}</p>
              <p v-else-if="detailFailed" class="text-[13px] text-muted"><ErrorText /></p>
              <p v-else-if="detail.length === 0" class="text-[13px] text-muted">{{ t('channels.satellites.noTransponders') }}</p>
              <div v-else class="max-h-72 overflow-auto rounded-sm border border-line">
                <table class="w-full border-collapse text-start text-[12.5px]" data-test="transponders">
                  <thead class="sticky top-0 bg-tile text-muted">
                    <tr>
                      <th v-for="c in TP_COLUMNS" :key="c" scope="col" class="px-2 py-1 text-start font-semibold">{{ t(`channels.satellites.col.${c}`) }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="(x, i) in detail" :key="i" class="border-t border-line-soft tabular-nums">
                      <td class="px-2 py-1">{{ number(x.frequency) }}</td>
                      <td class="px-2 py-1">{{ x.polarization }}</td>
                      <td class="px-2 py-1">{{ number(x.symbolRate) }}</td>
                      <td class="px-2 py-1">{{ x.fec ?? '' }}</td>
                      <td class="px-2 py-1">{{ x.system }}</td>
                      <td class="px-2 py-1">{{ x.modulation ?? '' }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </li>
        </ul>
      </template>
      <p v-if="filtered.length === 0" class="mt-4 text-[14px] text-muted">{{ t('channels.satellites.nothing') }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ErrorText from '@/components/ErrorText.vue'
import { api } from '@/api/client'
import { useSatelliteLabel } from '@/composables/useSatelliteLabel'
import type { SatelliteRow, Transponder } from '@/api/types'

const { t, locale, n: number } = useI18n()
const label = useSatelliteLabel()

const TP_COLUMNS = ['frequency', 'polarization', 'symbolRate', 'fec', 'system', 'modulation'] as const

const rows = ref<SatelliteRow[]>([])
const source = ref('')
const found = ref(false)
const loading = ref(true)
const failed = ref(false)
const query = ref('')
const open = ref('')
const detail = ref<Transponder[]>([])
const detailLoading = ref(false)
const detailFailed = ref(false)

// "19.2° E" without the name, for the second line and for the search.
function position(key: string): string {
  return label(key)
}

const filtered = computed(() => {
  const q = query.value.trim().toLocaleLowerCase(locale.value)
  return rows.value.filter((s) => !q || label(s.key, s.name).toLocaleLowerCase(locale.value).includes(q) || position(s.key).toLocaleLowerCase(locale.value).includes(q))
})
const groups = computed(() => [
  { id: 'inUse', rows: filtered.value.filter((s) => s.inUse) },
  { id: 'others', rows: filtered.value.filter((s) => !s.inUse) },
])

async function load() {
  try {
    const res = await api.channels.satellites()
    rows.value = res.satellites
    source.value = res.source
    found.value = res.found
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

// The transponders come one satellite at a time (the whole file has thousands).
async function toggle(s: SatelliteRow) {
  if (open.value === s.key) {
    open.value = ''
    return
  }
  open.value = s.key
  detail.value = []
  detailFailed.value = false
  if (s.transponders === 0) return // a position the file does not list: nothing to ask
  detailLoading.value = true
  try {
    const res = await api.channels.satelliteTransponders(s.key)
    if (open.value === s.key) detail.value = res.transponders
  } catch {
    if (open.value === s.key) detailFailed.value = true
  } finally {
    if (open.value === s.key) detailLoading.value = false
  }
}

onMounted(load)
</script>
