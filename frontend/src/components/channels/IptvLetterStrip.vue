<!--
  The A–Z strip right of the channel list and tiles (docs/IPTV_REWORK.md §2):
  tap a letter to jump, slide a finger (or the pointer) along it to scrub with
  a large letter showing, letters the list has nothing for are greyed, digits
  and symbols are "#". The page decides when it is worth its room (not for a
  short list, not while ordering). Positions use logical properties so the
  strip and the large letter flip with the text direction.
-->
<template>
  <nav ref="strip" class="relative flex shrink-0 touch-none select-none flex-col items-center justify-between py-1 text-[11px] leading-none" :aria-label="t('iptv.channels.letters')" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="up">
    <button v-for="l in letters" :key="l.letter" type="button" class="rounded-sm px-1.5 py-[3px]" :class="l.has ? 'text-muted hover:bg-tile-2 hover:text-text' : 'text-faint/60'" :disabled="!l.has" :aria-label="l.letter === '#' ? t('iptv.channels.lettersDigits') : l.letter" :data-letter="l.letter" @click="($event as MouseEvent).detail === 0 && emit('jump', l.letter)">{{ l.letter }}</button>
    <span v-if="scrubbing" class="pointer-events-none absolute top-1/2 flex h-16 w-16 -translate-y-1/2 items-center justify-center rounded-md bg-tile-2 text-[34px] font-semibold text-text shadow-lg" style="inset-inline-end: 2.5rem" aria-hidden="true" data-test="strip-letter">{{ scrubbing }}</span>
  </nav>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { letterAt, nearestLetter, stripLetters } from '@/lib/iptvChannels'

const props = defineProps<{ present: string[] }>()
const emit = defineEmits<{ jump: [letter: string] }>()
const { t } = useI18n()

const letters = computed(() => stripLetters(props.present))
const strip = ref<HTMLElement | null>(null)
const scrubbing = ref('')
let pointer = -1
let last = ''

function at(ev: PointerEvent): string | undefined {
  const e = strip.value
  if (!e) return undefined
  const r = e.getBoundingClientRect()
  return nearestLetter(letters.value, letterAt(ev.clientY, r.top, r.height, letters.value.length))
}
function show(ev: PointerEvent) {
  const l = at(ev)
  if (!l) return
  scrubbing.value = l
  if (l !== last) {
    last = l
    emit('jump', l)
  }
}
function down(ev: PointerEvent) {
  if (ev.button !== 0 && ev.pointerType === 'mouse') return
  pointer = ev.pointerId
  ;(ev.currentTarget as HTMLElement).setPointerCapture?.(ev.pointerId)
  last = ''
  show(ev)
}
function move(ev: PointerEvent) {
  if (ev.pointerId === pointer) show(ev)
}
function up(ev: PointerEvent) {
  if (ev.pointerId !== pointer) return
  pointer = -1
  scrubbing.value = ''
  last = ''
}
</script>
