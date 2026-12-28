<!--
  A QR code made in the browser from a text (a guest Wi-Fi, a link). The
  library is bundled; nothing is requested. White ground with a quiet zone on
  purpose: a code needs contrast in dark mode too. The text is never shown
  next to it (it may hold a password).
-->
<template>
  <img v-if="src" :src="src" :alt="alt" width="160" height="160" class="rounded-sm bg-white p-1.5" />
  <p v-else class="text-[12.5px] text-faint">{{ t('extensions.widgets.qrFailed') }}</p>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'

const props = defineProps<{ text: string; alt: string }>()
const { t } = useI18n()
const src = ref('')

watch(
  () => props.text,
  async (text) => {
    src.value = ''
    if (!text) return
    try {
      src.value = await QRCode.toDataURL(text, { margin: 0, width: 160, errorCorrectionLevel: 'M' })
    } catch {
      src.value = '' // too long for a code: the message below says so
    }
  },
  { immediate: true },
)
</script>
