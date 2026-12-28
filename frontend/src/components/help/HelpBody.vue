<!-- A section of the guide, drawn from its Markdown blocks. -->
<template>
  <div class="flex flex-col gap-3 text-[14px] leading-relaxed text-muted">
    <template v-for="(b, i) in parsed" :key="i">
      <p v-if="b.k === 'p'"><HelpInline :nodes="b.c" /></p>
      <h4 v-else-if="b.k === 'h'" class="mt-1 text-[14px] font-semibold text-text"><HelpInline :nodes="b.c" /></h4>
      <ul v-else-if="b.k === 'ul'" class="ms-5 list-disc space-y-1">
        <li v-for="(it, j) in b.items" :key="j"><HelpInline :nodes="it" /></li>
      </ul>
      <ol v-else-if="b.k === 'ol'" class="ms-5 list-decimal space-y-1">
        <li v-for="(it, j) in b.items" :key="j"><HelpInline :nodes="it" /></li>
      </ol>
      <pre v-else-if="b.k === 'code'" class="overflow-x-auto rounded-sm border border-line bg-field p-3 font-mono text-[12.5px] text-text">{{ b.v }}</pre>
      <blockquote v-else-if="b.k === 'quote'" class="border-s-2 border-line ps-3"><HelpInline :nodes="b.c" /></blockquote>
      <div v-else-if="b.k === 'table'" class="overflow-x-auto">
        <table class="w-full border-collapse text-start text-[13px]">
          <thead>
            <tr>
              <th v-for="(h, j) in b.head" :key="j" class="border-b border-line px-2 py-1 text-start font-semibold text-text"><HelpInline :nodes="h" /></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, j) in b.rows" :key="j">
              <td v-for="(c, k) in r" :key="k" class="border-b border-line-soft px-2 py-1 align-top"><HelpInline :nodes="c" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import HelpInline from './HelpInline.vue'
import { blocks } from '@/lib/helpMarkdown'

const props = defineProps<{ markdown: string }>()
const parsed = computed(() => blocks(props.markdown))
</script>
