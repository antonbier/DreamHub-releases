<!--
  Shown the first time a channel is starred in a visit: the star saved it, and
  here is the one-tap way to put it in a folder (or start one). Folders are
  otherwise found only by visiting Favourites or opening the ⋯ menu. It
  changes nothing by itself; Escape or "Not now" closes it.
-->
<template>
  <div class="fixed bottom-4 z-30 max-w-md rounded-sm border border-line bg-side p-3 text-[13.5px] shadow-lg" style="inset-inline-start: 1rem" role="status" data-test="star-note" @keydown.esc="emit('close')">
    <p class="font-semibold text-text">{{ t('iptv.channels.starNote.saved', { name }) }}</p>
    <p class="mt-0.5 text-[12.5px] text-muted">{{ folders.length > 0 ? t('iptv.channels.starNote.pick') : t('iptv.channels.starNote.none') }}</p>
    <div class="mt-2 flex flex-wrap gap-1.5">
      <button v-for="f in shown" :key="f.id" type="button" class="rounded-sm border border-line px-2 py-1 hover:bg-tile-2" @click="emit('folder', f.id)">{{ f.name }}</button>
      <form v-if="creating" class="flex gap-1" @submit.prevent="create">
        <input ref="nameEl" v-model="newName" type="text" maxlength="80" class="w-36 rounded-sm border border-line bg-field px-2 py-1" :aria-label="t('iptv.channels.folderName')" />
        <button type="submit" class="rounded-sm border border-line px-2 py-1 hover:bg-tile-2" :disabled="newName.trim() === ''">{{ t('iptv.channels.create') }}</button>
      </form>
      <button v-else type="button" class="rounded-sm border border-line px-2 py-1 text-accent hover:bg-tile-2" @click="startCreate">{{ t('iptv.channels.newFolder') }}</button>
      <button type="button" class="ms-auto rounded-sm px-2 py-1 text-muted hover:bg-tile-2" @click="emit('close')">{{ t('iptv.channels.starNote.notNow') }}</button>
    </div>
    <p v-if="error" class="mt-1.5 text-[12.5px] text-warn" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IptvFolder } from '@/api/types'

const props = defineProps<{ name: string; folders: IptvFolder[]; error?: string }>()
const emit = defineEmits<{ close: []; folder: [id: number]; create: [name: string] }>()
const { t } = useI18n()

const SHOWN = 6
const shown = computed(() => props.folders.slice(0, SHOWN))
const creating = ref(false)
const newName = ref('')
const nameEl = ref<HTMLInputElement | null>(null)
async function startCreate() {
  creating.value = true
  await nextTick()
  nameEl.value?.focus()
}
function create() {
  const n = newName.value.trim()
  if (n) emit('create', n)
}
</script>
