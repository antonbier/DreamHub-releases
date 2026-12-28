<!--
  Write Kodi files (POST /api/v1/media/kodi/plan, docs/RENAME_PLAN.md R6):
  the .nfo files and artwork Kodi reads, for recordings already named and
  sorted by the scheme — "<name>.nfo" and a film's poster, backdrop and logo
  next to the recording; tvshow.nfo, poster, backdrop, logo and the season
  posters in a series folder. A file that is there stays as it is: the
  preview lists it as kept. One confirm writes every listed file, all or
  nothing. Self-contained like SaveCoversPreview.
-->
<template>
  <div class="rounded-sm border border-line-soft bg-bg p-3" role="group" :aria-label="t('media.kodi.title')">
    <p class="text-[12px] text-faint">{{ t('plan.eyebrow') }}</p>

    <p v-if="busy && !items.length" class="mt-2 text-[13px] text-faint" aria-live="polite">{{ t('common.loading') }}</p>
    <template v-else>
      <p class="mt-2 text-[13.5px] text-text">{{ summary }}</p>
      <div class="mt-2 flex max-h-[420px] flex-col gap-2 overflow-y-auto text-[12.5px]">
        <section v-for="s in shows" :key="s.folder" class="rounded-sm bg-tile-2 px-2 py-1.5" data-testid="kodi-show">
          <p class="text-text">
            <Icon name="folder" :size="14" class="me-1 inline-block align-[-2px] text-muted" />{{ s.title }}
            <span class="break-all font-mono text-[12px] text-faint">{{ s.folder }}</span>
          </p>
          <p v-if="s.files?.length" class="break-all font-mono text-[12px] text-accent">{{ s.files.join(' · ') }}</p>
          <p v-if="s.kept?.length" class="break-all text-faint">{{ t('media.kodi.kept', { names: s.kept.join(' · ') }) }}</p>
        </section>
        <ul class="flex flex-col gap-1.5">
          <li v-for="it in items" :key="it.path" class="flex flex-wrap items-baseline gap-x-2" data-testid="kodi-item">
            <span :class="it.status === 'write' ? 'text-text' : 'text-faint'">{{ label(it) }}</span>
            <span v-if="it.kind" class="text-[11.5px] text-faint">{{ t(`media.kodi.kind.${it.kind}`) }}</span>
            <span v-if="it.status === 'write'" class="break-all font-mono text-[12px] text-accent">{{ (it.files ?? []).join(' · ') }}</span>
            <span v-else class="text-faint">— {{ reason(it) }}</span>
          </li>
        </ul>
      </div>
    </template>
    <p class="mt-2 text-[12px] text-faint">{{ t('media.kodi.hint') }}</p>
    <p v-if="!busy && !fanart" class="mt-1 text-[12px] text-faint" data-testid="kodi-no-fanart">{{ t('media.kodi.noFanart') }}</p>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <div class="mt-3 flex justify-end gap-2">
      <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="applying" @click="$emit('cancel')">
        {{ t('plan.cancel') }}
      </button>
      <button ref="confirmButton" type="button" class="btn-primary" :disabled="!plan || busy || applying" @click="confirm">
        {{ applying ? t('plan.applying') : t('media.kodi.confirm', { n: fileCount }, fileCount) }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import Icon from '@/components/Icon.vue'
import type { KodiItem, KodiShow, Plan } from '@/api/types'

const props = defineProps<{ paths: string[] }>()
const emit = defineEmits<{ cancel: []; done: [count: number] }>()

const { t, n } = useI18n()
const { planErrorMessage } = usePlanError()

const items = ref<KodiItem[]>([])
const shows = ref<KodiShow[]>([])
const fanart = ref(true)
const plan = ref<Plan | null>(null)
const busy = ref(false)
const applying = ref(false)
const error = ref('')

const fileCount = computed(() => plan.value?.changes.length ?? 0)
const summary = computed(() => {
  const write = items.value.filter((i) => i.status === 'write').length
  const has = items.value.filter((i) => i.status === 'has_files').length
  const skipped = items.value.filter((i) => i.status === 'skipped').length
  const parts = [t('media.kodi.willWrite', { n: fileCount.value }, fileCount.value)]
  if (write) parts.push(t('media.kodi.recordings', { n: write }, write))
  if (has) parts.push(t('media.kodi.hasFiles', { n: has }, has))
  if (skipped) parts.push(t('media.batch.skipped', { n: skipped }, skipped))
  return parts.join(' · ')
})

function label(it: KodiItem) {
  if (it.kind === 'episode' && it.episode) {
    return t('media.kodi.episode', { title: it.title, season: n(it.season ?? 0), episode: n(it.episode) })
  }
  return it.title
}

function reason(it: KodiItem) {
  if (it.status === 'has_files') return t('media.kodi.alreadyThere')
  const key = `error.media.${it.reason}`
  const text = t(key)
  return text === key ? (it.reason ?? '') : text
}

async function load() {
  busy.value = true
  error.value = ''
  plan.value = null
  try {
    const res = await api.media.kodiPlan(props.paths)
    items.value = res.items
    shows.value = res.shows ?? []
    fanart.value = res.fanart
    plan.value = res.plan ?? null
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function confirm() {
  if (!plan.value) return
  applying.value = true
  error.value = ''
  try {
    await api.plans.apply(plan.value.id)
    emit('done', fileCount.value)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

const confirmButton = ref<HTMLButtonElement | null>(null)
onMounted(async () => {
  await load()
  confirmButton.value?.focus()
})
</script>
