<!--
  "Continue watching" at the top of the recordings (MediaHub): what the box's
  player stopped in the middle of, read from the recordings' own cut lists —
  nothing extra is stored. Each can be taken up again in the browser or on the
  TV, from where it stopped. Nothing is shown when there is nothing to
  continue, or when DreamHub does not run on the box (it cannot read the cut
  lists then).
-->
<template>
  <section v-if="items.length > 0" class="mt-4" :aria-label="t('media.continue.title')">
    <h2 v-if="large" class="text-[18px] font-semibold text-text">{{ t('media.continue.title') }}</h2>
    <h2 v-else class="text-[13px] font-semibold text-muted">
      <button type="button" class="flex items-center gap-1.5 hover:text-text" :aria-expanded="open" data-test="continue-toggle" @click="toggle">
        <span aria-hidden="true" class="inline-block text-[10px] transition-transform" :class="open ? 'rotate-90' : 'rtl:rotate-180'">▶</span>
        {{ t('media.continue.title') }} ({{ items.length }})
      </button>
    </h2>
    <ul v-show="large || open" class="mt-2 flex flex-col">
      <li v-for="it in items" :key="it.path" class="border-b border-line-soft py-2.5 last:border-none">
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <div class="min-w-0 flex-1 basis-56">
            <p class="text-text" :class="large ? 'line-clamp-2 break-words text-[18px]' : 'truncate text-[14px]'" :title="it.title">{{ titleFromFileName(it.title) }}</p>
            <p :class="large ? 'text-[15px] text-muted' : 'text-[12.5px] text-muted'">
              {{ t('media.continue.at', { at: formatPosition(it.resume) }) }}<template v-if="it.length"> · {{ t('media.continue.of', { length: formatPosition(it.length) }) }}</template>
            </p>
            <div
              v-if="it.share"
              class="mt-1.5 h-1 w-full max-w-xs overflow-hidden rounded-full bg-field"
              role="progressbar"
              :aria-valuenow="Math.round(it.share * 100)"
              aria-valuemin="0"
              aria-valuemax="100"
              :aria-label="t('media.continue.progress', { title: it.title })"
            >
              <div class="h-full bg-accent" :style="{ width: `${Math.round(it.share * 100)}%` }" />
            </div>
          </div>
          <div class="flex shrink-0 gap-2">
            <button type="button" class="btn-primary" :class="large ? 'min-h-14 px-5 text-[17px]' : 'btn-sm'" :disabled="busy === it.path" @click="onTv(it)">{{ t('media.continue.onTv') }}</button>
            <RouterLink v-if="streamOn && it.share" class="btn-secondary btn-sm" :to="browserLink(it)">{{ t('media.continue.inBrowser') }}</RouterLink>
          </div>
        </div>
        <p v-if="errors[it.path]" class="mt-1 text-warn" :class="large ? 'text-[15px]' : 'text-[12.5px]'" role="alert">{{ errors[it.path] }}</p>
        <p v-else-if="started === it.path" class="mt-1 text-muted" :class="large ? 'text-[15px]' : 'text-[12.5px]'" role="status">{{ t('media.continue.started') }}</p>
      </li>
    </ul>
  </section>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { formatPosition } from '@/lib/format'
import { titleFromFileName } from '@/lib/titles'
import type { ContinueItem } from '@/api/types'

defineProps<{ streamOn: boolean; large?: boolean }>()
// The recordings page is for the recordings: this row starts folded (a short
// line with the count) and remembers what the person chose.
const OPEN_KEY = 'dreamhub.continue.open'
function readOpen(): boolean {
  try { return localStorage.getItem(OPEN_KEY) === '1' } catch { return false }
}
const open = ref(readOpen())
function toggle() {
  open.value = !open.value
  try { localStorage.setItem(OPEN_KEY, open.value ? '1' : '0') } catch { /* not remembered */ }
}
const { t } = useI18n()
const { planErrorMessage } = usePlanError()

const items = ref<ContinueItem[]>([])
const busy = ref('')
const started = ref('')
const errors = reactive<Record<string, string>>({})

onMounted(async () => {
  try {
    const res = await api.media.continue()
    items.value = res.available ? res.items : []
  } catch {
    items.value = [] // a convenience row: not worth an error on the page
  }
})

function browserLink(it: ContinueItem) {
  return { path: '/stream', query: { recording: it.path, title: it.title, at: (it.share ?? 0).toFixed(4) } }
}

async function onTv(it: ContinueItem) {
  busy.value = it.path
  started.value = ''
  delete errors[it.path]
  try {
    await api.media.playOnTv(it.path, it.title, it.resume)
    started.value = it.path
  } catch (err) {
    errors[it.path] = planErrorMessage(err)
  } finally {
    busy.value = ''
  }
}
</script>
