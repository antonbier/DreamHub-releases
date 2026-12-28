<!--
  Start page tile "Status": quiet while all is well (one line: "All in order"
  and the free disk space), and names what is not, each with the place that
  fixes it. It folds what were six tiles: hubs that are not fully available
  (with the same translated problem as the sidebar, PRINCIPLES.md "Hub status:
  always explain what's missing"), timers that clash on the tuners (the
  per-timer estimate of GET /api/v1/timers), a nearly full disk
  (GET /api/v1/media/disk), a newer DreamHub or waiting package and app updates,
  and Netcast sources that wait for the box. Each part is asked for only if the
  profile may see it; one that cannot be read is left out, not shown as a
  problem. Shows only; fixing happens in the hub that owns it.
-->
<template>
  <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
  <div v-else-if="problems.length === 0" class="flex flex-wrap items-center gap-x-5 gap-y-1 text-[13.5px] text-muted" data-test="status-ok">
    <span class="flex items-center gap-2 font-semibold text-text"><span class="h-2 w-2 rounded-full bg-ok" />{{ t('dashboard.statusTile.ok') }}</span>
    <span v-if="diskLine">{{ diskLine }}</span>
    <span v-if="conflictsKnown">{{ t('dashboard.conflictsTile.none') }}</span>
  </div>
  <div v-else data-test="status-problems">
    <ul class="flex flex-col">
      <li v-for="p in problems" :key="p.key" class="flex items-baseline gap-2.5 border-b border-line-soft py-2 last:border-none">
        <span class="h-1.5 w-1.5 shrink-0 translate-y-[-1px] rounded-full bg-warn" />
        <span class="min-w-0 flex-1 text-[14px] text-text">{{ p.text }}<span v-if="p.detail" class="block text-[12.5px] text-muted">{{ p.detail }}</span></span>
        <RouterLink v-if="p.to" :to="p.to" class="shrink-0 text-[13px] text-accent hover:underline">{{ p.link }}</RouterLink>
      </li>
    </ul>
  </div>
  <!-- The film database is the one optional extra worth a hint: said once here, not on every page that could use it. -->
  <p v-if="!loading && tmdbOff" class="mt-2 text-[12.5px] text-faint">
    {{ t('dashboard.hubsTile.tmdbOff') }}
    <RouterLink to="/settings/media#tmdb" class="text-accent hover:underline">{{ t('dashboard.hubsTile.tmdbOffLink') }}</RouterLink>
  </p>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { useHubLabel } from '@/composables/useHubLabel'
import { useProblem } from '@/composables/useProblem'
import { raisesAlarm, realProblems } from '@/lib/attention'
import { formatBoxSize } from '@/lib/format'
import type { Disk, HubStatus, NetcastHubSource, Timer } from '@/api/types'

interface Problem { key: string; text: string; detail?: string; to?: RouteLocationRaw; link?: string }

const { t, locale } = useI18n()
const { can } = useAuth()
const { hubLabel } = useHubLabel()
const { describe } = useProblem()
const loading = ref(true)
const hubs = ref<HubStatus[]>([])
const timers = ref<Timer[] | null>(null)
const disks = ref<Disk[]>([])
const selfVersion = ref('')
const appUpdates = ref(0)
const waitingSources = ref<string[]>([])

// A disk this full is a problem; below it the free space is just said.
const FULL_PERCENT = 90

const conflictsKnown = computed(() => timers.value !== null && !timers.value.some((x) => x.conflict && x.end > Date.now() / 1000))
const fullDisk = computed(() => disks.value.find((d) => d.usedPercent != null && d.usedPercent >= FULL_PERCENT))
const diskLine = computed(() => {
  const d = disks.value[0]
  return d ? t('media.diskFree', { free: formatBoxSize(d.freeText, locale.value), capacity: formatBoxSize(d.capacityText, locale.value) }) : ''
})
const tmdbOff = computed(() => hubs.value.some((h) => h.enabled && h.problems.some((p) => p.code === 'connector.notConfigured' && p.params?.connector === 'TMDB')))

const problems = computed<Problem[]>(() => {
  const out: Problem[] = []
  const nowSec = Date.now() / 1000
  const clashes = (timers.value ?? []).filter((x) => x.conflict && x.end > nowSec)
  if (clashes.length) out.push({ key: 'conflicts', text: t('dashboard.statusTile.conflicts', { n: clashes.length }, clashes.length), to: '/timers', link: t('dashboard.conflictsTile.open') })
  if (fullDisk.value) out.push({ key: 'disk', text: t('dashboard.statusTile.diskFull', { free: formatBoxSize(fullDisk.value.freeText, locale.value) }), to: '/media', link: t('dashboard.statusTile.openRecordings') })
  for (const h of hubs.value.filter((x) => x.enabled && raisesAlarm(x.status, x.problems)))
    out.push({ key: `hub-${h.id}`, text: hubLabel(h), detail: realProblems(h.problems).map(describe).join(' · ') || t('status.noDetail') })
  if (selfVersion.value) out.push({ key: 'self', text: t('dashboard.updatesTile.self', { version: selfVersion.value }), to: '/settings/system', link: t('dashboard.updatesTile.openSystem') })
  if (appUpdates.value > 0) out.push({ key: 'apps', text: t('dashboard.updatesTile.waiting', { n: appUpdates.value }, appUpdates.value), to: '/apps', link: t('dashboard.updatesTile.openApps') })
  if (waitingSources.value.length) out.push({ key: 'iptv', text: t('dashboard.iptvSourcesTile.waiting', { names: waitingSources.value.join(', ') }), to: '/iptv', link: t('dashboard.iptvSourcesTile.open') })
  return out
})

const refuse = () => Promise.reject(new Error('not for this profile'))
onMounted(async () => {
  // The quick parts decide when the line appears; the slow ones (updates ask the net)
  // add their line when they arrive instead of holding the tile in "Loading".
  const admin = can('settings.global')
  const slow = [
    (can('system') ? api.admin.selfUpdate() : refuse()).then((v) => { if (v.latest) selfVersion.value = v.latest.version }),
    (can('system') ? api.apps.updates() : refuse()).then((v) => { appUpdates.value = v.count }),
    (can('channels.manage') ? api.netcast.sources() : refuse()).then((v) => { waitingSources.value = v.sources.filter((s: NetcastHubSource) => s.state === 'waiting').map((s: NetcastHubSource) => s.name) }),
  ].map((p) => p.catch(() => {}))
  void slow
  await Promise.allSettled([
    (admin ? api.hubs() : refuse()).then((v) => { hubs.value = v.hubs }),
    api.timers().then((v) => { timers.value = v.timers }),
    api.media.disk().then((v) => { disks.value = v.disks }),
  ])
  loading.value = false
})
</script>
