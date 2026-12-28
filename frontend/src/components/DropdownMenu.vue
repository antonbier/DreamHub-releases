<!--
  A small popover menu: trigger slot + panel slot. Closes on an outside
  click or Escape (DESIGN.md, Interaction: "Esc closes dialogs, menus and
  the drawer"). Used by the language switcher and the user menu. The
  trigger button is told it opens a popup and whether it is open. The panel
  never grows taller than the window and scrolls inside itself (the app
  shell hides overflow, so a taller panel could not be reached — W48).
  Opening moves focus into the panel, Up/Down move between its controls,
  and closing with Escape returns focus to the trigger.
-->
<template>
  <div ref="root" class="relative">
    <span ref="triggerWrap" @click="toggle">
      <slot name="trigger" :open="open" />
    </span>
    <div
      v-if="open"
      ref="panel"
      class="absolute z-20 max-h-[calc(100dvh-5rem)] min-w-[220px] overflow-y-auto overscroll-contain rounded-lg border border-line bg-tile py-1.5 shadow-lg"
      :class="placement === 'up' ? 'bottom-full mb-2 inset-s-0' : 'inset-e-0 mt-2'"
      @keydown.esc.stop="closeAndRefocus"
      @keydown="onPanelKey"
    >
      <slot name="panel" :close="close" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

// `up` opens the panel above the trigger: for a trigger in a bar at the bottom of the window.
defineProps<{ placement?: 'down' | 'up' }>()
const open = ref(false)
const root = ref<HTMLElement | null>(null)
const triggerWrap = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled])'
const trigger = () => triggerWrap.value?.querySelector<HTMLElement>('button, a[href]') ?? null
const items = () => Array.from(panel.value?.querySelectorAll<HTMLElement>(FOCUSABLE) ?? [])

watch(open, async (isOpen) => {
  const t = trigger()
  t?.setAttribute('aria-haspopup', 'true')
  t?.setAttribute('aria-expanded', String(isOpen))
  if (isOpen) {
    await nextTick()
    items()[0]?.focus()
  }
})
onMounted(() => {
  const t = trigger()
  t?.setAttribute('aria-haspopup', 'true')
  t?.setAttribute('aria-expanded', 'false')
})
function closeAndRefocus() {
  close()
  trigger()?.focus()
}
function onPanelKey(e: KeyboardEvent) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  const list = items()
  if (list.length === 0) return
  e.preventDefault()
  const at = list.indexOf(document.activeElement as HTMLElement)
  const next = e.key === 'ArrowDown' ? (at + 1) % list.length : (at - 1 + list.length) % list.length
  list[next].focus()
}

function toggle() {
  open.value = !open.value
}
function close() {
  open.value = false
}
function onDocClick(e: MouseEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) close()
}
function onKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || !open.value) return
  // Focus that was lost inside the panel (a click on its text) still goes back to the trigger.
  const active = document.activeElement
  const lost = !active || active === document.body || !!root.value?.contains(active)
  close()
  if (lost) trigger()?.focus()
}

onMounted(() => {
  document.addEventListener('mousedown', onDocClick)
  document.addEventListener('keydown', onKeydown)
})
onBeforeUnmount(() => {
  document.removeEventListener('mousedown', onDocClick)
  document.removeEventListener('keydown', onKeydown)
})

defineExpose({ close })
</script>
