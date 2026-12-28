<!--
  "Not in your library" (docs/PLAN_LIBRARY_UX3.md, V6, decision D4): below the
  library's own results, the titles of the same search that the request
  manager (Jellyseerr / TMDB) knows and no server has, each with the state it
  has there. The heart remembers a title on the watchlist as it does anywhere.
  A request is a plan with a preview (V7): the seasons of a series to choose,
  the person confirms, the state is read back; it needs the right
  `library.request`. The group is absent without a request manager, and says so quietly when it does
  not answer.
-->
<template>
  <!-- No request manager: an administrator is told once why this group is missing, with the way to set it up. -->
  <p v-if="!configured && done && canSetUp && props.q.trim().length >= 2" class="mt-8 text-[13.5px] text-muted" data-testid="discover-not-set-up">
    {{ t('library.discover.notSetUp') }}
    <RouterLink to="/settings/library#jellyseerr" class="text-accent hover:underline">{{ t('library.discover.notSetUpLink') }}</RouterLink>
  </p>
  <section v-if="shown" class="mt-8" :aria-label="t('library.discover.title')" data-testid="library-discover">
    <h2 class="text-[16px] font-semibold">{{ t('library.discover.title') }}</h2>
    <p v-if="stale" class="mt-1 text-[12.5px] text-faint" data-testid="discover-stale">{{ t('library.discover.stale') }}</p>
    <p v-else-if="offline" class="mt-1 text-[13.5px] text-muted" role="status" data-testid="discover-off">{{ t('library.discover.off') }}</p>
    <p v-else-if="done && items.length === 0" class="mt-1 text-[13.5px] text-muted" role="status" data-testid="discover-none">{{ t('library.discover.none', { query: q }) }}</p>
    <ul class="mt-3 grid list-none grid-cols-[repeat(auto-fill,minmax(130px,1fr))] gap-3.5 p-0" data-testid="discover-grid">
      <li v-for="r in items" :key="`${r.kind}:${r.tmdb}`" class="min-w-0" data-testid="discover-card">
        <div class="relative">
          <PosterImage
            :library="r.poster ? { instance: 'tmdb', kind: 'poster', ref: r.poster } : undefined"
            :plex-width="240"
            fill
            lazy
            class="aspect-[2/3] !h-auto"
          />
          <span style="inset-inline-start: 4px" class="absolute top-1 rounded-xs bg-black/70 px-1.5 py-0.5">
            <RememberButton bare :kind="r.kind" :title="r.title" :year="r.year" :ids="r.ids" source="search" />
          </span>
        </div>
        <span class="mt-1 block truncate text-[13.5px] font-medium" :title="r.title">{{ r.title }}</span>
        <span class="block truncate text-[12.5px] text-muted">{{ subline(r) }}</span>
        <span class="block truncate text-[12.5px]" :class="r.state === 'available' ? 'text-ok' : 'text-faint'" :data-testid="`discover-state-${r.tmdb}`">{{ stateText(r.state) }}</span>
        <button v-if="canRequest(r)" type="button" class="mt-1 rounded-md border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2 disabled:opacity-60" :disabled="planning" :data-testid="`discover-request-${r.tmdb}`" @click="startRequest(r)">{{ t('library.request.button') }}</button>
      </li>
    </ul>
    <p v-if="notice" class="mt-3 text-[13.5px] text-ok" role="status" data-testid="discover-notice">{{ notice }}</p>
    <div v-if="target" class="mt-3 max-w-[60ch]" data-testid="discover-plan">
      <fieldset v-if="seasons.length > 1" class="mb-3 rounded-md border border-line p-3" data-testid="discover-seasons">
        <legend class="px-1 text-[13px] text-muted">{{ t('library.request.seasons') }}</legend>
        <label v-for="se in seasons" :key="se.number" class="me-4 inline-flex items-center gap-1.5 py-0.5 text-[13.5px]">
          <input type="checkbox" :checked="picked.includes(se.number)" :disabled="planning || (picked.length === 1 && picked.includes(se.number))" :data-testid="`discover-season-${se.number}`" @change="toggleSeason(se.number)" />
          {{ t('library.request.season', { n: se.number, count: se.episodes }) }}
        </label>
      </fieldset>
      <PlanPreview v-if="plan" :plan="plan" :confirm-label="t('library.request.confirm')" :busy="applying" :error="planError" @confirm="apply" @cancel="cancel">
        <p>{{ t('library.request.preview', { title: target.title }) }}</p>
      </PlanPreview>
      <p v-else-if="planError" class="text-[13.5px] text-warn" role="alert" data-testid="discover-error">{{ planError }}</p>
    </div>
    <p v-else-if="planError" class="mt-3 text-[13.5px] text-warn" role="alert" data-testid="discover-error">{{ planError }}</p>
    <div v-if="more" class="mt-4 text-center">
      <button type="button" class="rounded-md border border-line px-4 py-2 text-[14px] font-medium hover:bg-tile-2 disabled:opacity-60" :disabled="loading" data-testid="discover-more" @click="load(page + 1)">
        {{ t('library.grid.more') }}
      </button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryDiscoverItem, LibraryRequestState, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import { useAuth } from '@/composables/useAuth'
import { usePlanError } from '@/composables/usePlanError'
import PosterImage from '@/components/enrich/PosterImage.vue'
import RememberButton from '@/components/library/LibraryRememberButton.vue'

const props = defineProps<{
  q: string
  /** Only films, only series, or both. */
  kind?: 'film' | 'series'
}>()
const { t } = useI18n()
const { can } = useAuth()
const { planErrorMessage } = usePlanError()

const canSetUp = computed(() => can('settings.global'))
const configured = ref(false)
const offline = ref(false)
const stale = ref(false)
const done = ref(false)
const loading = ref(false)
const page = ref(1)
const totalPages = ref(1)
const all = ref<LibraryDiscoverItem[]>([])
let seq = 0
let timer: ReturnType<typeof setTimeout> | undefined

const items = computed(() => (props.kind ? all.value.filter((r) => r.kind === props.kind) : all.value))
const more = computed(() => done.value && !offline.value && page.value < totalPages.value)
// Nothing is shown for a short search, without a request manager, or while it is still unknown.
const shown = computed(() => configured.value && props.q.trim().length >= 2)

async function load(p: number) {
  const mine = ++seq
  const q = props.q.trim()
  loading.value = true
  try {
    const r = await api.library.discover(q, p)
    if (mine !== seq) return
    configured.value = r.configured
    offline.value = r.configured && !r.available && !r.stale
    stale.value = r.stale
    page.value = r.page
    totalPages.value = r.totalPages
    all.value = p > 1 ? [...all.value, ...r.items] : r.items
  } catch {
    if (mine !== seq) return
    offline.value = configured.value
    if (p === 1) all.value = []
  } finally {
    if (mine === seq) {
      done.value = true
      loading.value = false
    }
  }
}

// A request: a plan with a preview (the seasons of a series first), confirmed
// by the person, then the state is read back from the request manager.
const target = ref<LibraryDiscoverItem | null>(null)
const plan = ref<Plan | null>(null)
const seasons = ref<{ number: number; episodes: number }[]>([])
const picked = ref<number[]>([])
const planning = ref(false)
const applying = ref(false)
const planError = ref('')
const notice = ref('')

function canRequest(r: LibraryDiscoverItem): boolean {
  return can('library.request') && (r.state === 'none' || r.state === 'declined')
}
async function makePlan() {
  if (!target.value) return
  planning.value = true
  planError.value = ''
  try {
    const body = { kind: target.value.kind, tmdb: target.value.tmdb, title: target.value.title }
    // Every season ticked is the same as asking for all of them.
    const some = seasons.value.length > 0 && picked.value.length < seasons.value.length
    plan.value = (await api.library.requestPlan(some ? { ...body, seasons: picked.value } : body)).plan
  } catch (err) {
    plan.value = null
    planError.value = planErrorMessage(err)
  } finally {
    planning.value = false
  }
}
async function startRequest(r: LibraryDiscoverItem) {
  notice.value = ''
  planError.value = ''
  plan.value = null
  seasons.value = []
  picked.value = []
  target.value = r
  if (r.kind === 'series') {
    planning.value = true
    try {
      seasons.value = (await api.library.requestSeasons(r.tmdb)).seasons
      picked.value = seasons.value.map((x) => x.number)
    } catch {
      /* without the list the whole series is previewed */
    } finally {
      planning.value = false
    }
  }
  await makePlan()
}
function toggleSeason(n: number) {
  picked.value = picked.value.includes(n) ? picked.value.filter((x) => x !== n) : [...picked.value, n].sort((a, b) => a - b)
  void makePlan()
}
function cancel() {
  target.value = null
  plan.value = null
  planError.value = ''
}
async function apply() {
  if (!plan.value || !target.value) return
  const r = target.value
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    target.value = null
    notice.value = t('library.request.done')
    try {
      const back = await api.library.requests([`${r.kind}:${r.tmdb}`])
      const st = back.states[`${r.kind}:${r.tmdb}`]
      if (st) all.value = all.value.map((x) => (x.kind === r.kind && x.tmdb === r.tmdb ? { ...x, state: st } : x))
    } catch {
      /* the card keeps its old line until the next search */
    }
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

function stateText(s: LibraryRequestState): string {
  return s === 'none' ? t('library.discover.notRequested') : t(`library.request.state.${s}`)
}
function subline(r: LibraryDiscoverItem): string {
  const kind = t(r.kind === 'film' ? 'library.kind.film' : 'library.kind.series')
  return r.year ? `${kind} · ${r.year}` : kind
}

watch(
  () => props.q,
  (q) => {
    clearTimeout(timer)
    cancel()
    seq++
    done.value = false
    if (q.trim().length < 2) {
      all.value = []
      return
    }
    timer = setTimeout(() => void load(1), 300)
  },
  { immediate: true },
)
onBeforeUnmount(() => clearTimeout(timer))
</script>
