<!--
  A small switch inside a tile: one tile, several views of the same kind of
  thing (recordings: newest · not watched · largest). Plain buttons with
  aria-pressed; the choice is kept in the tile for as long as the page is open.
-->
<template>
  <div class="mb-3 inline-flex flex-wrap gap-1" role="group" :aria-label="label">
    <button
      v-for="o in options"
      :key="o.id"
      type="button"
      class="rounded-full border px-2.5 py-0.5 text-[12.5px]"
      :class="modelValue === o.id ? 'border-accent text-text' : 'border-line text-muted hover:text-text'"
      :aria-pressed="modelValue === o.id"
      :data-test="`switch-${o.id}`"
      @click="emit('update:modelValue', o.id)"
    >{{ o.label }}</button>
  </div>
</template>

<script setup lang="ts">
defineProps<{ modelValue: string; options: { id: string; label: string }[]; label?: string }>()
const emit = defineEmits<{ 'update:modelValue': [id: string] }>()
</script>
