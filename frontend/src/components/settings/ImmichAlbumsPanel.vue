<!--
  Settings → TV → Immich: which albums of the photo server the TV shows (setting `immich.albums`, a hidden
  field edited through the page's settings form, like the TV card: drafts, errors and the unsaved-changes
  guard work as everywhere). Empty = every album. The list comes from the server itself (`GET /tv/photo-albums`).
  Also the scope of the TV's photo timeline (`immich.scope`): only the chosen albums (default) or the whole library.
-->
<template>
  <div class="mt-4 border-t border-line-soft pt-4" data-testid="immich-albums">
    <h3 class="text-[14px] font-semibold">{{ t('settings.immichAlbums.title') }}</h3>
    <p v-if="loading" class="mt-1 text-[13px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="!answer || !answer.configured" class="mt-1 text-[13px] text-muted">{{ t('settings.immichAlbums.notSetUp') }}</p>
    <p v-else-if="!answer.ok" class="mt-1 text-[13px] text-warn" role="alert">{{ t('settings.immichAlbums.offline') }}</p>
    <template v-else>
      <fieldset class="mt-2" data-testid="immich-scope">
        <legend class="text-[13px] font-medium">{{ t('settings.immichAlbums.scopeTitle') }}</legend>
        <label v-for="s in SCOPES" :key="s" class="mt-1 flex items-start gap-2 text-[13.5px] text-text">
          <input type="radio" name="immich-scope" class="mt-1 accent-(--dh-accent)" :value="s" :checked="scope === s" :data-testid="`immich-scope-${s}`" @change="props.form.setValue(SCOPE_KEY, s)" />
          <span>{{ t(`settings.immichAlbums.scope.${s}`) }}</span>
        </label>
        <p v-if="scope === 'library'" class="mt-1 text-[12.5px] text-warn">{{ t('settings.immichAlbums.scopeLibraryWarn') }}</p>
      </fieldset>
      <p class="mt-3 text-[12.5px] text-faint">{{ t('settings.immichAlbums.hint') }}</p>
      <div class="mt-2 flex gap-3 text-[13px]">
        <button type="button" class="text-accent hover:underline" @click="chooseAll">{{ t('settings.immichAlbums.all') }}</button>
        <button type="button" class="text-accent hover:underline" @click="chooseNone">{{ t('settings.immichAlbums.none') }}</button>
      </div>
      <div class="mt-2 grid gap-1 [grid-template-columns:repeat(auto-fill,minmax(260px,1fr))]">
        <label v-for="a in answer.albums" :key="a.id" class="flex items-center gap-2 text-[13.5px] text-text">
          <input type="checkbox" class="accent-(--dh-accent)" :checked="isOn(a.id)" :data-testid="`immich-album-${a.id}`" @change="toggle(a.id, ($event.target as HTMLInputElement).checked)" />
          <span class="truncate">{{ a.name }}</span>
          <span class="text-faint">{{ a.count }}</span>
        </label>
      </div>
      <p v-if="chosenCount === 0" class="mt-1 text-[12.5px] text-warn">{{ t('settings.immichAlbums.noneChosen') }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { useSettingsForm } from '@/composables/useSettingsForm'
import type { PhotoAlbumsAnswer } from '@/api/types'

const props = defineProps<{ form: ReturnType<typeof useSettingsForm> }>()
const { t } = useI18n()
const KEY = 'immich.albums'
const SCOPE_KEY = 'immich.scope'
const SCOPES = ['albums', 'library'] as const
const scope = computed(() => (String(props.form.drafts[SCOPE_KEY] ?? 'albums') === 'library' ? 'library' : 'albums'))

const answer = ref<PhotoAlbumsAnswer | null>(null)
const loading = ref(true)

onMounted(async () => {
  try {
    answer.value = await api.photoAlbums()
  } catch {
    answer.value = null
  } finally {
    loading.value = false
  }
})

// The draft is a comma list; empty means every album.
function draftSet(): Set<string> | null {
  const raw = String(props.form.drafts[KEY] ?? '').trim()
  return raw === '' ? null : new Set(raw.split(',').map((x) => x.trim()).filter(Boolean))
}
function isOn(id: string): boolean {
  const s = draftSet()
  return s === null || s.has(id)
}
const chosenCount = computed(() => (answer.value?.albums ?? []).filter((a) => isOn(a.id)).length)

function write(ids: string[]) {
  const all = (answer.value?.albums ?? []).map((a) => a.id)
  // every album chosen is the same as no choice: the setting stays empty (new albums show up by themselves)
  props.form.setValue(KEY, ids.length === all.length ? '' : ids.join(','))
}
function toggle(id: string, on: boolean) {
  const all = (answer.value?.albums ?? []).map((a) => a.id)
  const now = new Set(all.filter((x) => isOn(x)))
  if (on) now.add(id)
  else now.delete(id)
  write(all.filter((x) => now.has(x)))
}
function chooseAll() {
  write((answer.value?.albums ?? []).map((a) => a.id))
}
function chooseNone() {
  // an empty draft would mean every album: a single-id list that is none of ours keeps "none" explicit
  props.form.setValue(KEY, 'none')
}
</script>
