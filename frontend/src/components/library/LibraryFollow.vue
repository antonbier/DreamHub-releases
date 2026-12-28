<!--
  Following a series (docs/PLAN_LIBRARY.md, decisions 9–12): the person's
  intent — a level (*Remember · Tell me · Suggest*), the daily flag and a
  pause. It is DreamHub's own note, shared by the household; it changes
  nothing on a server or the box, so it is saved at once and *Stop following*
  undoes it. *Do it myself* needs a confirmed rule and is not offered yet.
-->
<template>
  <section class="mt-4 max-w-[60ch] rounded-lg border border-line bg-tile px-4 py-3" :aria-label="t('library.follow.title')" data-testid="library-follow">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-[15px] font-semibold">{{ t('library.follow.title') }}</h2>
      <button
        v-if="state === 'ready' && !follow"
        type="button"
        class="rounded-md border border-line px-3 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60"
        :disabled="busy"
        data-testid="follow-start"
        @click="save({ level: 'tell' })"
      >{{ t('library.follow.start') }}</button>
      <button
        v-else-if="follow"
        type="button"
        class="rounded-md border border-line px-3 py-1 text-[13.5px] hover:bg-tile-2 disabled:opacity-60"
        :disabled="busy"
        data-testid="follow-stop"
        @click="stop"
      >{{ t('library.follow.stop') }}</button>
    </div>
    <p v-if="state === 'ready' && !follow" class="mt-1 text-[13px] text-muted" data-testid="follow-hint">{{ t('library.follow.hint') }}</p>
    <p v-if="state === 'failed'" class="mt-2 text-[13px] text-warn" role="alert">{{ t('library.follow.failed') }}</p>
    <template v-if="follow">
      <fieldset class="mt-2 border-0 p-0" :disabled="busy">
        <legend class="sr-only">{{ t('library.follow.level') }}</legend>
        <div class="flex flex-wrap gap-x-4 gap-y-1">
          <label v-for="l in LEVELS" :key="l" class="flex items-center gap-1.5 text-[14px]">
            <input type="radio" name="follow-level" :value="l" :checked="follow.level === l" :data-testid="`follow-level-${l}`" @change="save({ level: l })" />
            {{ t(`library.follow.levels.${l}`) }}
          </label>
        </div>
      </fieldset>
      <p class="mt-1 text-[13px] text-muted" data-testid="follow-explain">{{ t(`library.follow.explain.${follow.level}`) }}</p>
      <div class="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[13.5px]">
        <label class="flex items-center gap-1.5">
          <input type="checkbox" :checked="follow.daily" :disabled="busy" data-testid="follow-daily" @change="save({ daily: ($event.target as HTMLInputElement).checked })" />
          {{ t('library.follow.daily') }}
        </label>
        <label class="flex items-center gap-1.5">
          <input type="checkbox" :checked="follow.paused" :disabled="busy" data-testid="follow-paused" @change="save({ paused: ($event.target as HTMLInputElement).checked })" />
          {{ t('library.follow.paused') }}
        </label>
      </div>
      <p v-if="follow.recordBox" class="mt-1 text-[12.5px] text-faint">{{ t('library.follow.box', { box: recordBoxName }) }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LibraryFollow } from '@/api/types'
import { useBoxesStore } from '@/stores/boxes'

const props = defineProps<{ instance: string; itemRef: string }>()
const { t } = useI18n()
const boxes = useBoxesStore()
// The box that will record, by its name (never the internal id such as "main").
const recordBoxName = computed(() => boxes.boxes.find((b) => b.id === follow.value?.recordBox)?.name ?? follow.value?.recordBox ?? '')

const LEVELS = ['remember', 'tell', 'suggest'] as const
const follow = ref<LibraryFollow | null>(null)
const state = ref<'loading' | 'ready' | 'failed'>('loading')
const busy = ref(false)

async function read() {
  state.value = 'loading'
  try {
    follow.value = (await api.library.follow(props.instance, props.itemRef)).follow
    state.value = 'ready'
  } catch {
    state.value = 'failed'
  }
}

async function save(change: Partial<Pick<LibraryFollow, 'level' | 'daily' | 'paused'>>) {
  const now = follow.value
  busy.value = true
  try {
    follow.value = (await api.library.setFollow(props.instance, props.itemRef, {
      level: change.level ?? now?.level ?? 'tell',
      daily: change.daily ?? now?.daily ?? false,
      paused: change.paused ?? now?.paused ?? false,
    })).follow
    state.value = 'ready'
  } catch {
    state.value = 'failed'
  } finally {
    busy.value = false
  }
}

async function stop() {
  busy.value = true
  try {
    await api.library.stopFollow(props.instance, props.itemRef)
    follow.value = null
    state.value = 'ready'
  } catch {
    state.value = 'failed'
  } finally {
    busy.value = false
  }
}

onMounted(read)
watch(() => [props.instance, props.itemRef], read)
</script>
