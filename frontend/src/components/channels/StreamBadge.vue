<!--
  The badge of an entry the box fetches over the network instead of from a
  tuner: "IPTV", or "Netcast", with what DreamHub knows more (Vavoo, the
  Netcast source). One component for the bouquet, the edit mode, the preview
  and the finder, so it shows in every state.
-->
<template>
  <span
    v-if="stream"
    class="shrink-0 rounded-sm border border-line px-1 text-[10.5px] font-semibold text-muted"
    :title="vavoo ? t('channels.stream.vavooTip') : t('channels.stream.tip')"
    data-test="stream-badge"
  >
    {{ label }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ stream?: 'iptv' | 'netcast' | ''; source?: string; vavoo?: boolean }>()
const { t } = useI18n()
const label = computed(() => {
  const base = props.stream === 'netcast' ? t('channels.stream.netcast') : t('channels.stream.iptv')
  if (props.vavoo) return `${base} · ${t('channels.stream.vavoo')}`
  return props.source ? `${base} · ${props.source}` : base
})
</script>
