<!--
  The underline tab bar every hub uses (DESIGN.md, "Tab bar"): one look, one
  keyboard behaviour. With `to` on the items it is a row of links
  (the address says which tab: aria-current); without, a tablist of buttons
  (v-model, arrow keys / Home / End move between tabs, only the current tab
  is in the Tab order). A row wider than the screen scrolls sideways and
  fades at the cut-off. An item's label can be replaced through the `item`
  slot (a dot for unsaved changes, a count).
-->
<template>
  <nav v-if="links" ref="el" class="flex gap-1 overflow-x-auto border-b border-line-soft" :class="{ 'scroll-fade': more }" :aria-label="ariaLabel" @scroll.passive="measure">
    <RouterLink
      v-for="item in items"
      :key="item.id"
      :to="item.to!"
      class="tab-item"
      :class="item.id === modelValue ? 'tab-item-active' : 'tab-item-idle'"
      :aria-current="item.id === modelValue ? 'page' : undefined"
    >
      <slot name="item" :item="item" :active="item.id === modelValue">{{ item.label }}</slot>
    </RouterLink>
  </nav>
  <div v-else ref="el" class="flex gap-1 overflow-x-auto border-b border-line-soft" :class="{ 'scroll-fade': more }" role="tablist" :aria-label="ariaLabel" @scroll.passive="measure" @keydown="onKeydown">
    <button
      v-for="item in items"
      :key="item.id"
      type="button"
      role="tab"
      :id="idPrefix ? `${idPrefix}-tab-${item.id}` : undefined"
      :aria-controls="idPrefix ? `${idPrefix}-panel` : undefined"
      :aria-selected="item.id === modelValue"
      :tabindex="item.id === modelValue ? 0 : -1"
      class="tab-item"
      :class="item.id === modelValue ? 'tab-item-active' : 'tab-item-idle'"
      @click="emit('update:modelValue', item.id)"
    >
      <slot name="item" :item="item" :active="item.id === modelValue">{{ item.label }}</slot>
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import { useScrollMore } from '@/composables/useScrollMore'

export interface TabItem {
  id: string
  label: string
  /** Makes the bar a row of links. */
  to?: RouteLocationRaw
}

// `idPrefix` ties each tab to the panel below it: the tab gets `<prefix>-tab-<id>`
// and points to `<prefix>-panel`, which the page gives role="tabpanel" and
// aria-labelledby of the current tab.
const props = defineProps<{ items: TabItem[]; modelValue?: string; ariaLabel?: string; idPrefix?: string }>()
const emit = defineEmits<{ 'update:modelValue': [id: string] }>()

const el = ref<HTMLElement | null>(null)
const { more, measure } = useScrollMore(el)
watch(() => props.items.length, () => void nextTick(measure))
const links = computed(() => props.items.some((i) => i.to !== undefined))

// On a phone the row is cut off: the current tab is scrolled into sight, so
// a page opened on its fifth tab shows which one it is.
function revealActive() {
  const active = el.value?.querySelector<HTMLElement>('.tab-item-active')
  active?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}
onMounted(() => void nextTick(revealActive))
watch(() => props.modelValue, () => void nextTick(revealActive))

function onKeydown(e: KeyboardEvent) {
  const rtl = getComputedStyle(el.value!).direction === 'rtl'
  const keys: Record<string, number> = { ArrowRight: rtl ? -1 : 1, ArrowLeft: rtl ? 1 : -1 }
  const here = props.items.findIndex((i) => i.id === props.modelValue)
  let next = -1
  if (e.key in keys) next = (here + keys[e.key] + props.items.length) % props.items.length
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = props.items.length - 1
  if (next < 0) return
  e.preventDefault()
  emit('update:modelValue', props.items[next].id)
  void nextTick(() => el.value?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus())
}
</script>
