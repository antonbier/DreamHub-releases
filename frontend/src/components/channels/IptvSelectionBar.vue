<!--
  The bar of the selection mode on the IPTV Channels screen: tick several
  channels, then file them all in a folder (which also makes them favourites)
  in one go. Without it, filing 30 channels is 30 menus, and a phone has no
  drag and drop. It changes nothing until a folder is picked.
-->
<template>
  <div class="sticky bottom-0 z-20 -mx-6 mt-4 border-t border-line bg-side px-6 py-2 below-md:-mx-4 below-md:px-4" role="region" :aria-label="t('iptv.channels.select.bar')" data-test="selection-bar" @keydown.esc="emit('done')">
    <div class="flex flex-wrap items-center gap-2 text-[13.5px]">
      <span class="font-semibold text-text" role="status" aria-live="polite">{{ t('iptv.channels.select.count', { n: count }, count) }}</span>
      <button type="button" class="rounded-sm border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="busy" @click="emit('clear')">{{ t('iptv.channels.select.clear') }}</button>
      <button type="button" class="btn-primary px-3 py-1" :disabled="count === 0 || busy" :aria-expanded="open" data-test="file-into" @click="open = !open">{{ t('iptv.channels.select.fileInto') }}</button>
      <button v-if="canBouquet" type="button" class="rounded-sm border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="count === 0 || busy" data-test="select-bouquet" @click="emit('bouquet')">{{ t('iptv.channels.makeBouquet') }}</button>
      <button v-if="canBouquet" type="button" class="rounded-sm border border-line px-2.5 py-1 hover:bg-tile-2" :disabled="count === 0 || busy" data-test="select-look" @click="emit('look')">{{ t('iptv.channels.select.look') }}</button>
      <button type="button" class="ms-auto rounded-sm px-2.5 py-1 text-muted hover:bg-tile-2" @click="emit('done')">{{ t('iptv.channels.select.done') }}</button>
    </div>
    <div v-if="open && count > 0" class="mt-2 flex flex-wrap gap-1.5 text-[13.5px]">
      <button type="button" class="rounded-sm border border-line px-2 py-1 hover:bg-tile-2" :disabled="busy" @click="emit('folder', 0)">{{ t('iptv.channels.noFolderStar') }}</button>
      <button v-for="f in folders" :key="f.id" type="button" class="rounded-sm border border-line px-2 py-1 hover:bg-tile-2" :disabled="busy" @click="emit('folder', f.id)">{{ f.name }}</button>
      <form v-if="creating" class="flex gap-1" @submit.prevent="create">
        <input ref="nameEl" v-model="newName" type="text" maxlength="80" class="w-36 rounded-sm border border-line bg-field px-2 py-1" :aria-label="t('iptv.channels.folderName')" />
        <button type="submit" class="rounded-sm border border-line px-2 py-1 hover:bg-tile-2" :disabled="newName.trim() === '' || busy">{{ t('iptv.channels.create') }}</button>
      </form>
      <button v-else type="button" class="rounded-sm border border-line px-2 py-1 text-accent hover:bg-tile-2" @click="startCreate">{{ t('iptv.channels.newFolder') }}</button>
    </div>
    <p v-if="error" class="mt-1.5 text-[12.5px] text-warn" role="alert">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { IptvFolder } from '@/api/types'

defineProps<{ count: number; folders: IptvFolder[]; busy?: boolean; error?: string; canBouquet?: boolean }>()
const emit = defineEmits<{ clear: []; done: []; folder: [id: number]; create: [name: string]; bouquet: []; look: [] }>()
const { t } = useI18n()

const open = ref(false)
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
