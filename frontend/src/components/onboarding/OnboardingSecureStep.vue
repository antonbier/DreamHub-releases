<!-- Only says that a secure connection exists; the set-up is in Settings → General. -->
<template>
  <OnboardingStepFrame :title="t('onboarding.secure.title')" :subtitle="t('onboarding.secure.subtitle')" show-back show-skip @next="$emit('next')" @skip="$emit('skip')" @back="$emit('back')">
    <p class="max-w-[440px] text-[13.5px] text-muted">{{ t('onboarding.secure.body') }}</p>
    <RouterLink to="/settings/general#secure" class="mt-3 inline-block text-[13.5px] text-accent hover:underline" @click="$emit('later')">
      {{ t('onboarding.secure.open') }}
    </RouterLink>
  </OnboardingStepFrame>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import OnboardingStepFrame from './OnboardingStepFrame.vue'

defineEmits<{ next: []; skip: []; back: []; later: [] }>()
const { t } = useI18n()
</script>
