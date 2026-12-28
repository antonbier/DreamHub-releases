<!--
  The menu of one channel on the IPTV Channels screen: which folder it is in
  (a star is given with the folder), a new folder, and "hide" — the channel or
  its whole group, for this profile only, with a way back under "Hidden".
  One menu for the whole screen, fixed under the button that opened it, so
  the tiles (which clip their content) cannot cut it off. Escape or a click
  outside closes it; the first entry has the focus.
-->
<template>
  <div class="fixed inset-0 z-40" @click.self="emit('close')" @keydown.esc.prevent="emit('close')">
    <div
      ref="menuEl"
      class="absolute w-64 rounded-sm border border-line bg-side p-1 text-[14px] shadow-lg"
      :style="{ insetBlockStart: `${top}px`, insetInlineEnd: `${inlineEnd}px` }"
      role="menu"
      :aria-label="t('iptv.channels.moreFor', { name })"
    >
      <p class="px-3 pb-1 pt-1.5 text-[12px] text-faint">{{ folder === -1 ? t('iptv.channels.folderStar') : t('iptv.channels.folder') }}</p>
      <button type="button" role="menuitemradio" :aria-checked="folder === 0" class="flex w-full items-center justify-between gap-2 rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" @click="emit('folder', 0)">
        <span class="truncate">{{ folder === -1 ? t('iptv.channels.noFolderStar') : t('iptv.channels.noFolder') }}</span>
        <Icon v-if="folder === 0" name="check" :size="14" />
      </button>
      <button v-for="f in folders" :key="f.id" type="button" role="menuitemradio" :aria-checked="folder === f.id" class="flex w-full items-center justify-between gap-2 rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" @click="emit('folder', f.id)">
        <span class="truncate">{{ f.name }}</span>
        <Icon v-if="folder === f.id" name="check" :size="14" />
      </button>
      <form v-if="creating" class="flex gap-1 px-2 py-1" @submit.prevent="create">
        <input ref="nameEl" v-model="newName" type="text" class="min-w-0 grow rounded-sm border border-line bg-field px-2 py-1 text-[13.5px]" maxlength="80" :aria-label="t('iptv.channels.folderName')" :placeholder="t('iptv.channels.folderName')" />
        <button type="submit" class="rounded-sm border border-line px-2 py-1 text-[13px] hover:bg-tile-2" :disabled="newName.trim() === ''">{{ t('iptv.channels.create') }}</button>
      </form>
      <button v-else type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start text-accent hover:bg-tile-2" @click="startCreate">{{ t('iptv.channels.newFolder') }}</button>
      <p v-if="error" class="px-3 pb-1 text-[12.5px] text-warn" role="alert">{{ error }}</p>
      <hr class="my-1 border-line-soft" />
      <button v-if="canWatch" type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" data-test="menu-watch" @click="emit('watch')">{{ t('iptv.watch.button') }}</button>
      <button v-if="canBouquet" type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" data-test="menu-bouquet" @click="emit('bouquet')">{{ t('iptv.channels.makeBouquet') }}</button>
      <button type="button" role="menuitem" class="block w-full rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" @click="emit('hide')">{{ t('iptv.channels.hideChannel') }}</button>
      <button v-if="group" type="button" role="menuitem" class="block w-full truncate rounded-sm px-3 py-1.5 text-start hover:bg-tile-2" @click="emit('hideGroup')">{{ t('iptv.channels.hideGroup', { group }) }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import type { IptvFolder } from '@/api/types'

const props = defineProps<{
  name: string
  group?: string
  folders: IptvFolder[]
  // The folder the channel is in (0: none); a channel that is no favourite yet has none.
  folder: number
  anchor: HTMLElement
  error?: string
  canBouquet?: boolean
  // Watch here: the stream is an http(s) address a browser may play.
  canWatch?: boolean
}>()
const emit = defineEmits<{ close: []; folder: [id: number]; create: [name: string]; hide: []; hideGroup: []; bouquet: []; watch: [] }>()
const { t } = useI18n()

const menuEl = ref<HTMLElement | null>(null)
const nameEl = ref<HTMLInputElement | null>(null)
const creating = ref(false)
const newName = ref('')

const rect = props.anchor.getBoundingClientRect()
const rtl = document.documentElement.dir === 'rtl'
const top = Math.min(rect.bottom + 4, Math.max(8, window.innerHeight - 360))
const inlineEnd = Math.max(8, rtl ? rect.left : window.innerWidth - rect.right)

async function startCreate() {
  creating.value = true
  await nextTick()
  nameEl.value?.focus()
}
function create() {
  const name = newName.value.trim()
  if (name) emit('create', name)
}
onMounted(() => menuEl.value?.querySelector<HTMLElement>('button')?.focus())
</script>
