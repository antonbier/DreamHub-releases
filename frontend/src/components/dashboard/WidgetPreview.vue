<!--
  A drawn outline of a dashboard widget for the gallery: grey bars and boxes in
  the widget's shape, nothing real in it. Decorative (aria-hidden): the card's
  title and sentence say what the widget is. Colours are the design tokens, so
  it follows the light and dark theme; sizes are in rem/% and there is no
  left/right, so it mirrors in right-to-left.
-->
<template>
  <div class="h-[72px] overflow-hidden rounded-xs border border-line-soft bg-tile p-2" aria-hidden="true" :data-preview="kind">
    <div v-if="kind === 'player'" class="flex h-full items-center gap-2">
      <div class="h-full w-[38%] shrink-0 rounded-xs bg-line" />
      <div class="flex min-w-0 flex-1 flex-col gap-1.5">
        <div class="h-2 w-3/4 rounded-full bg-muted" />
        <div class="h-1.5 w-1/2 rounded-full bg-line" />
        <div class="mt-1 flex gap-1.5">
          <span v-for="n in 4" :key="n" class="size-3.5 rounded-full bg-accent" :class="n === 2 ? '' : 'opacity-50'" />
        </div>
      </div>
    </div>

    <div v-else-if="kind === 'posters'" class="flex h-full items-end gap-1.5">
      <div v-for="n in 5" :key="n" class="flex h-full min-w-0 flex-1 flex-col justify-end rounded-xs bg-line" :class="n > 4 ? 'below-sm:hidden' : ''">
        <div v-if="n % 2 === 1" class="h-[3px] rounded-full bg-accent" :style="{ width: 30 + n * 10 + '%' }" />
      </div>
    </div>

    <div v-else-if="kind === 'keys'" class="grid h-full grid-cols-4 content-center gap-1.5">
      <span v-for="n in 8" :key="n" class="mx-auto size-4 rounded-full" :class="n === 2 || n === 3 ? 'bg-accent opacity-60' : 'bg-line'" />
    </div>

    <div v-else-if="kind === 'meter'" class="flex h-full flex-col justify-center gap-2">
      <div v-for="w in [88, 62, 40]" :key="w" class="flex items-center gap-2">
        <div class="h-1.5 w-1/4 rounded-full bg-line" />
        <div class="h-2 flex-1 rounded-full bg-tile-2"><div class="h-full rounded-full bg-accent" :style="{ width: w + '%' }" /></div>
      </div>
    </div>

    <div v-else-if="kind === 'status'" class="flex h-full flex-col justify-center gap-2">
      <div v-for="(c, i) in ['ok', 'ok', 'warn']" :key="i" class="flex items-center gap-2">
        <span class="size-2.5 shrink-0 rounded-full" :class="c === 'ok' ? 'bg-ok' : 'bg-warn'" />
        <div class="h-1.5 flex-1 rounded-full bg-line" />
        <div class="h-1.5 w-1/5 rounded-full bg-line-soft" />
      </div>
    </div>

    <div v-else-if="kind === 'steps'" class="flex h-full flex-col justify-center gap-2">
      <div v-for="n in 3" :key="n" class="flex items-center gap-2">
        <span class="size-3 shrink-0 rounded-xs border" :class="n === 1 ? 'border-ok bg-ok' : 'border-line'" />
        <div class="h-1.5 rounded-full bg-line" :style="{ width: 90 - n * 14 + '%' }" />
      </div>
    </div>

    <div v-else-if="kind === 'chips'" class="grid h-full grid-cols-4 grid-rows-2 gap-1.5">
      <span v-for="n in 8" :key="n" class="rounded-xs bg-line" :class="n > 4 ? 'opacity-60' : ''" />
    </div>

    <div v-else class="flex h-full flex-col justify-center gap-2">
      <div v-for="n in 3" :key="n" class="flex items-center gap-2">
        <div class="h-1.5 w-[14%] shrink-0 rounded-full bg-accent opacity-70" />
        <div class="h-1.5 rounded-full bg-line" :style="{ width: 86 - n * 12 + '%' }" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { previewOf } from '@/lib/widgetGallery'

const props = defineProps<{ type: string }>()
const kind = computed(() => previewOf(props.type))
</script>
