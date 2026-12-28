<!-- One line of the guide: text, bold, italic, code and links, never markup. -->
<template>
  <template v-for="(n, i) in nodes" :key="i">
    <template v-if="n.t === 'text'">{{ n.v }}</template>
    <strong v-else-if="n.t === 'strong'" class="font-semibold text-text"><HelpInline :nodes="n.c" /></strong>
    <em v-else-if="n.t === 'em'"><HelpInline :nodes="n.c" /></em>
    <code v-else-if="n.t === 'code'" class="rounded-xs bg-field px-1 font-mono text-[0.92em] text-text">{{ n.v }}</code>
    <a v-else-if="n.t === 'link' && isWebLink(n.href)" :href="n.href" target="_blank" rel="noopener noreferrer" class="text-accent hover:underline"><HelpInline :nodes="n.c" /></a>
    <HelpInline v-else-if="n.t === 'link'" :nodes="n.c" />
  </template>
</template>

<script setup lang="ts">
import { isWebLink, type Inline } from '@/lib/helpMarkdown'

defineProps<{ nodes: Inline[] }>()
</script>
