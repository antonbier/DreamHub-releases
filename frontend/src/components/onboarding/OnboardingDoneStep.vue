<template>
  <OnboardingStepFrame :title="t('onboarding.done.title')" :subtitle="t('onboarding.done.subtitle')" show-back :next-label="t('onboarding.done.finish')" @next="$emit('finish')" @back="$emit('back')">
    <div class="flex flex-col items-center gap-3 rounded-sm border border-line bg-field p-5">
      <img v-if="qrDataUrl" :src="qrDataUrl" :alt="t('onboarding.done.qrAlt')" width="176" height="176" class="rounded-sm bg-white p-2" />
      <p class="max-w-[280px] text-center text-[12.5px] text-faint">{{ origin }}</p>
    </div>
    <p class="mt-4 text-[13.5px] text-muted">{{ t('onboarding.done.next') }}</p>
    <button type="button" class="mt-1 text-[13px] text-accent hover:underline" @click="help.open('first-steps')">{{ t('onboarding.done.help') }}</button>
  </OnboardingStepFrame>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import QRCode from 'qrcode'
import OnboardingStepFrame from './OnboardingStepFrame.vue'
import { useHelp } from '@/composables/useHelp'
import { api } from '@/api/client'
import { LOOPBACK } from '@/lib/externalPlayer'

defineEmits<{ finish: []; back: [] }>()
const { t } = useI18n()
const help = useHelp()

// The page's own address — unless it is the box's or server's loopback
// (opened on that machine itself), which a phone can't reach: then the LAN
// address the backend names.
const origin = ref(location.origin)
const qrDataUrl = ref('')

onMounted(async () => {
  if (LOOPBACK.test(location.hostname)) {
    try {
      const address = (await api.health()).address
      if (address && !LOOPBACK.test(new URL(address).hostname)) origin.value = address
    } catch {
      // The page's own address, as before.
    }
  }
  try {
    qrDataUrl.value = await QRCode.toDataURL(origin.value, { margin: 0, width: 176 })
  } catch {
    // No QR code, still show the URL text above — good enough to type in
    // by hand.
  }
})
</script>
