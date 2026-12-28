<!--
  The profile's starred internet channels as the same tiles as on the IPTV
  page (docs/IPTV_REWORK.md §6): the station logo or picon, what is on now
  with its progress, the song of a radio station. A tap plays the channel on
  the TV when the profile may control it; everything else (streams, folders,
  details) is on the IPTV page, one link away. Used by the start page's
  "Internet favourites" tile and the simple view's TV page. The lists of the
  few sources the shown favourites come from are opened the way the IPTV page
  opens them; where one cannot be opened (or none can) the favourites are the
  plain links they were before.
-->
<template>
  <div>
    <p v-if="loading" class="text-[13px] text-faint">{{ t('common.loading') }}</p>
    <p v-else-if="failed" class="text-[13px] text-faint"><ErrorText /></p>
    <p v-else-if="favourites.length === 0" class="text-[13px] text-faint" :class="large ? '!text-[17px] !text-muted' : ''">{{ t('dashboard.iptvTile.empty') }}</p>
    <template v-else>
      <div v-if="rows.length > 0" class="grid gap-3" :style="{ gridTemplateColumns: `repeat(auto-fill, minmax(${TILE_MIN_WIDTH}px, 1fr))` }" data-test="favourite-tiles">
        <NetcastTile v-for="r in rows" :key="r.key" :row="r" :guide="guide[r.key]" :now-sec="nowSec" :playing="playing === r.key" :busy="starting === r.key" :can-play="canPlay" :clock="clock" :title="titles[r.key]" show-source @play="play(r)" />
      </div>
      <ul v-else class="flex flex-wrap gap-2">
        <li v-for="f in favourites.slice(0, limit)" :key="f.provider + f.channel">
          <RouterLink :to="{ path: '/iptv', query: { tab: 'channels', q: f.name } }" class="inline-flex max-w-[220px] items-center gap-1.5 truncate rounded-sm border border-line px-2.5 py-1 text-[13.5px] text-text hover:bg-tile-2">
            <Icon name="star-filled" :size="12" class="shrink-0 text-accent" />
            <span class="truncate">{{ f.name }}</span>
          </RouterLink>
        </li>
      </ul>
      <p v-if="rows.length > 0 && !canPlay" class="mt-2 text-[12.5px] text-faint">{{ t('netcast.readOnlyHint') }}</p>
      <p v-if="status" class="mt-2 text-[13px] text-muted" role="status">{{ status }}</p>
      <p v-if="problem" class="mt-2 text-[13px] text-warn" role="alert">{{ problem }}</p>
      <RouterLink :to="{ path: '/iptv', query: { tab: 'channels', scope: 'fav' } }" class="mt-2 inline-block text-[13px] text-accent hover:underline" :class="large ? '!text-[16px]' : ''">{{ t('dashboard.iptvTile.all', { n: favourites.length }) }}</RouterLink>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import Icon from '@/components/Icon.vue'
import NetcastTile from '@/components/channels/NetcastTile.vue'
import type { NetcastRow } from '@/components/channels/NetcastTile.vue'
import { useAuth } from '@/composables/useAuth'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import { TILE_MIN_WIDTH, channelKey, nameRef } from '@/lib/iptvChannels'
import type { IptvFavourite, NetcastNowNext } from '@/api/types'

const props = withDefaults(defineProps<{ limit?: number; large?: boolean }>(), { limit: 12, large: false })
const { t, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const { can } = useAuth()

const MAX_SOURCES = 6
const canPlay = computed(() => can('control'))
const clock = (s: number) => formatMoment(s * 1000, 'time', locale.value, timeZone.value)

const favourites = ref<IptvFavourite[]>([])
const rows = ref<NetcastRow[]>([])
const guide = reactive<Record<string, NetcastNowNext>>({})
const titles = reactive<Record<string, string>>({})
const loading = ref(true)
const failed = ref(false)
const nowSec = ref(Date.now() / 1000)
const playing = ref('')
const starting = ref('')
const status = ref('')
const problem = ref('')
let tick: ReturnType<typeof setInterval> | undefined

async function play(r: NetcastRow) {
  if (!canPlay.value || starting.value) return
  starting.value = r.key
  status.value = problem.value = ''
  try {
    await api.netcast.play(r.token, r.c.id)
    playing.value = r.key
    status.value = t('iptv.tiles.playing', { name: r.c.name })
  } catch (err) {
    problem.value = t('iptv.tiles.failed', { reason: planErrorMessage(err) })
  } finally {
    starting.value = ''
  }
}

// The rows of the shown favourites: each source's list is read once, a
// favourite is found in it by its identity (or by name, for one migrated by name).
async function openRows(favs: IptvFavourite[], hidden: Set<string>) {
  const sources = await api.netcast.sources()
  const byRef = new Map(sources.sources.filter((s) => s.state === 'ready' || s.state === 'fetch').map((s) => [s.ref ?? `netcast:${s.id}`, s]))
  const wanted = [...new Set(favs.map((f) => f.provider))].filter((p) => byRef.has(p)).slice(0, MAX_SOURCES)
  const opened = await Promise.all(
    wanted.map(async (p) => {
      const s = byRef.get(p)!
      try {
        return { s, list: await api.netcast.read(s.id) }
      } catch {
        return null // that source stays out; the others show
      }
    }),
  )
  const lists = new Map(opened.flatMap((o) => (o ? [[o.s.ref ?? `netcast:${o.s.id}`, o] as const] : [])))
  const out: NetcastRow[] = []
  for (const f of favs) {
    const o = lists.get(f.provider)
    if (!o || hidden.has(channelKey(f.provider, f.channel))) continue
    const c = o.list.channels.find((x) => (x.ref ?? nameRef(x.name)) === f.channel || nameRef(x.name) === f.channel)
    if (c && !c.adult) out.push({ key: `${o.s.id}:${c.id}`, sid: o.s.id, provider: f.provider, source: o.s.name, token: o.list.token, c })
  }
  return out
}

// Set false the moment the tiles go away: every awaited step below checks it,
// so a late answer starts no more work (report L01).
let active = true
// One refresh at a time; a minute tick that finds one out is skipped.
let looking = false

// A programme that has ended is not "now" any more, whatever the last answer said.
function dropExpired() {
  for (const [key, g] of Object.entries(guide)) {
    if (g.now && g.now.end <= nowSec.value) {
      if (g.next && g.next.end > nowSec.value) guide[key] = { next: g.next }
      else delete guide[key]
    }
  }
}

// What runs now (television) or is playing (a station), for the tiles shown.
async function look() {
  if (!active || looking) return
  looking = true
  try {
    nowSec.value = Date.now() / 1000
    dropExpired()
    const byToken = new Map<string, NetcastRow[]>()
    for (const r of rows.value) {
      if (!byToken.has(r.token)) byToken.set(r.token, [])
      byToken.get(r.token)!.push(r)
    }
    await Promise.all(
      [...byToken.entries()].map(async ([token, rs]) => {
        const tv = rs.filter((r) => !r.c.radio)
        const radio = rs.filter((r) => r.c.radio)
        if (tv.length > 0) {
          try {
            const res = await api.netcast.guide(token, tv.map((r) => r.c.id))
            if (!active) return
            for (const r of tv) {
              const g = res.programmes[String(r.c.id)]
              if (g) guide[r.key] = g
              // A complete answer without this channel: nothing runs there
              // now, so the old title must not stay. While the guide is still
              // loading, the absence says nothing (report L03).
              else if (!res.loading) delete guide[r.key]
            }
          } catch {
            /* the programme is a bonus */
          }
        }
        if (!active) return
        if (radio.length > 0) {
          try {
            const res = await api.netcast.radioTitles(token, radio.map((r) => r.c.id))
            if (!active) return
            const named = new Map(res.titles.map((x) => [x.id, x.title]))
            for (const r of radio) {
              const title = named.get(r.c.id)
              if (title) titles[r.key] = title
              else delete titles[r.key]
            }
          } catch {
            /* likewise */
          }
        }
      }),
    )
  } finally {
    looking = false
  }
}

onMounted(async () => {
  try {
    const lib = await api.netcast.library()
    if (!active) return
    favourites.value = lib.favourites
    const hidden = new Set(lib.hidden.filter((h) => h.kind === 'channel').map((h) => channelKey(h.provider, h.key)))
    loading.value = false
    if (lib.favourites.length > 0) {
      try {
        const opened = (await openRows(lib.favourites.slice(0, props.limit), hidden)).slice(0, props.limit)
        if (!active) return
        rows.value = opened
      } catch {
        if (!active) return
        rows.value = [] // the links stay
      }
      if (rows.value.length > 0) {
        void look()
        tick = setInterval(() => void look(), 60000)
      }
    }
  } catch {
    if (active) failed.value = true
  } finally {
    if (active) loading.value = false
  }
})
onBeforeUnmount(() => {
  active = false
  clearInterval(tick)
})
</script>
