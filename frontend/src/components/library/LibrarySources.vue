<!--
  The other servers a title is on, and the person's correction of the match
  (docs/PLAN_LIBRARY.md, decision 4). The index joins two servers' copies
  only on a sure id; when that is wrong or missing, the person says so here:
  *Not the same title* takes this copy out, *Same title as …* joins it with
  another one, *Undo my correction* drops it. Every correction shows a
  preview first and is kept through a resync and a server taken away and
  added back.
-->
<template>
  <div class="grid grid-cols-[minmax(0,1fr)_minmax(0,24rem)] items-start gap-x-8 gap-y-4 below-md:grid-cols-1" data-testid="library-sources">
   <div class="min-w-0">
    <slot />
    <ul v-if="others.length" class="mt-2 grid list-none gap-2 p-0" data-testid="library-other-sources">
      <li v-for="s in others" :key="`${s.instance}/${s.ref}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-line bg-tile px-4 py-3">
        <span class="flex items-center gap-2 font-medium">
          <span class="inline-block h-2 w-2 rounded-full" :class="isBoxInstance(s.instance) || byId.get(s.instance)?.online ? 'bg-ok' : 'bg-warn'" role="img" :aria-label="t(isBoxInstance(s.instance) || byId.get(s.instance)?.online ? 'library.servers.online' : 'library.servers.offline')" />
          {{ nameOf(s.instance) }}
        </span>
        <span v-if="s.instance === instance" class="text-[13.5px] text-muted" data-testid="library-source-same-server">{{ t('library.merge.sameServer') }}</span>
        <span v-if="s.title !== title" class="text-[13.5px] text-muted">{{ s.title }}</span>
        <span v-if="isBoxInstance(s.instance) && s.box" class="text-[13.5px] text-muted" data-testid="library-source-count">{{ t('library.boxPage.count', { n: s.box.files }, s.box.files) }}</span>
        <RouterLink :to="target(s)" class="text-[13.5px] text-accent hover:underline" data-testid="library-source-open">{{ t('library.merge.open') }}</RouterLink>
      </li>
    </ul>
   </div>

   <section class="min-w-0 rounded-lg border border-line px-4 py-3" :aria-labelledby="headingId" data-testid="library-correction">
    <h3 :id="headingId" class="text-[14px] font-semibold">{{ t('library.merge.heading') }}</h3>
    <p class="mt-1 text-[13px] text-muted">{{ t('library.merge.explain') }}</p>
    <div class="mt-3 flex flex-wrap items-center gap-2 text-[13px]">
      <button v-if="rows.length > 1" type="button" class="rounded-md border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="busy" data-testid="library-split" @click="preview('split')">{{ t('library.merge.split') }}</button>
      <button type="button" class="rounded-md border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="busy" :aria-expanded="picking" data-testid="library-link-open" @click="picking = !picking">{{ t('library.merge.link') }}</button>
      <button v-if="corrected" type="button" class="rounded-md border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="busy" data-testid="library-reset" @click="preview('reset')">{{ t('library.merge.reset') }}</button>
      <span v-if="corrected" class="text-faint">{{ t('library.merge.corrected') }}</span>
    </div>

    <div v-if="picking && !plan" class="mt-3" data-testid="library-link-picker">
      <label class="block text-[13px] text-muted">
        {{ t('library.merge.search') }}
        <input v-model="q" type="search" class="mt-1 w-full rounded-md border border-line bg-field px-2 py-1 text-text" data-testid="library-link-search" @input="search" />
      </label>
      <ul v-if="found.length" class="mt-2 grid list-none gap-1 p-0">
        <li v-for="r in found" :key="`${r.instance}/${r.ref}`">
          <button type="button" class="flex w-full items-center justify-between gap-3 rounded-md border border-line px-3 py-1.5 text-start hover:bg-tile-2" data-testid="library-link-candidate" @click="preview('link', r)">
            <span class="truncate">{{ r.title }}<span v-if="r.year" class="text-muted"> · {{ r.year }}</span></span>
            <span class="shrink-0 text-[12px] text-muted">{{ nameOf(r.instance) }}</span>
          </button>
        </li>
      </ul>
      <p v-else-if="q.trim() && searched" class="mt-2 text-[13px] text-muted">{{ t('library.merge.none') }}</p>
    </div>

    <div v-if="plan" class="mt-3" data-testid="library-link-plan">
      <PlanPreview :plan="plan" :confirm-label="t('library.merge.confirm')" :busy="applying" :error="error" @confirm="apply" @cancel="cancel">
        <p>{{ t(`library.merge.preview.${op}`, { title, server: serverName, other: otherLabel }) }}</p>
        <p class="mt-1 text-[12.5px] text-muted">{{ t('library.merge.previewHint') }}</p>
      </PlanPreview>
    </div>
    <p v-else-if="error" class="mt-2 text-[13.5px] text-warn" role="alert">{{ error }}</p>
   </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryLinkOp, LibraryRow, Plan } from '@/api/types'
import PlanPreview from '@/components/PlanPreview.vue'
import { useLibrary } from '@/composables/useLibrary'
import { useLibraryBoxes } from '@/composables/useLibraryBoxes'
import { usePlanError } from '@/composables/usePlanError'
import { isBoxInstance, itemTarget } from '@/lib/libraryLinks'

const props = defineProps<{ instance: string; itemRef: string; title: string; kind: 'film' | 'series' }>()
// `loaded` hands the page the same rows, so it does not ask for them a second time.
const emit = defineEmits<{ changed: []; loaded: [rows: LibraryRow[]] }>()
const { t } = useI18n()
const { instances, instanceLabel } = useLibrary()
const { planErrorMessage } = usePlanError()
const boxSources = useLibraryBoxes()
void boxSources.load()

const headingId = `library-correction-${Math.random().toString(36).slice(2, 8)}`
const byId = computed(() => new Map(instances.value.map((i) => [i.id, i])))
// A recording of the box is a source too; it is named for what it is.
const nameOf = (id: string) => (isBoxInstance(id) ? (boxSources.nameOf(id) ? t('library.box.chip', { name: boxSources.nameOf(id) }) : t('library.box.name')) : (byId.value.has(id) ? instanceLabel(id) : id))
const serverName = computed(() => nameOf(props.instance))

const rows = ref<LibraryRow[]>([])
const corrected = ref(false)
const others = computed(() => rows.value.filter((r) => !(r.instance === props.instance && r.ref === props.itemRef)))

const picking = ref(false)
const q = ref('')
const found = ref<LibraryRow[]>([])
const searched = ref(false)
const plan = ref<Plan | null>(null)
const op = ref<LibraryLinkOp>('split')
const chosen = ref<LibraryRow | null>(null)
const busy = ref(false)
const applying = ref(false)
const error = ref('')
const otherLabel = computed(() => (chosen.value ? `${chosen.value.title} (${nameOf(chosen.value.instance)})` : ''))

const target = (r: LibraryRow) => itemTarget(byId.value.get(r.instance)?.kind, r.instance, r.ref, r.kind, r.box?.folder, boxSources.boxIdOf(r.instance))

async function load() {
  try {
    const res = await api.library.sources(props.instance, props.itemRef)
    rows.value = res.sources
    corrected.value = res.corrected
    emit('loaded', res.sources)
  } catch {
    // The page works without it; a server that does not answer shows no extra rows.
    rows.value = []
    corrected.value = false
  }
}

let timer: ReturnType<typeof setTimeout> | undefined
function search() {
  clearTimeout(timer)
  timer = setTimeout(async () => {
    if (!q.value.trim()) {
      found.value = []
      searched.value = false
      return
    }
    try {
      const p = await api.library.items({ q: q.value, tab: props.kind === 'film' ? 'films' : 'series', limit: 20 })
      // Everything of the same kind except the entry this copy already belongs to.
      const mine = new Set(rows.value.map((r) => `${r.instance}/${r.ref}`))
      found.value = p.items.flatMap((r) => (r.sources ?? [{ instance: r.instance, ref: r.ref }]).map((s) => ({ ...r, instance: s.instance, ref: s.ref })))
        .filter((r) => !mine.has(`${r.instance}/${r.ref}`))
    } catch {
      found.value = []
    }
    searched.value = true
  }, 250)
}

async function preview(which: LibraryLinkOp, other?: LibraryRow) {
  error.value = ''
  busy.value = true
  op.value = which
  chosen.value = other ?? null
  try {
    const body = { op: which, instance: props.instance, ref: props.itemRef, ...(other ? { target: { instance: other.instance, ref: other.ref } } : {}) }
    plan.value = (await api.library.linkPlan(body)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

function cancel() {
  plan.value = null
  error.value = ''
}

async function apply() {
  if (!plan.value) return
  applying.value = true
  error.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    picking.value = false
    q.value = ''
    found.value = []
    await load()
    emit('changed')
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

onMounted(load)
watch(() => [props.instance, props.itemRef], () => {
  plan.value = null
  picking.value = false
  void load()
})
</script>
