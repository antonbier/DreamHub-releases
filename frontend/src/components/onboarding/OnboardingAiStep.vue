<!--
  AI in the setup assistant: what it brings, in the words of what a person does
  with it, and the way to the real setup (Settings → AI: provider, access,
  budget). Nothing is entered here: the three-step form in Settings is the one
  place a key is typed, so there is one way to do it and it is the tested one.
-->
<template>
  <OnboardingStepFrame
    :title="t('onboarding.ai.title')"
    :subtitle="t('onboarding.ai.subtitle')"
    show-back
    :next-label="t('onboarding.ai.later')"
    @next="$emit('next')"
    @back="$emit('back')"
  >
    <ul class="mb-4 flex flex-col gap-2">
      <li v-for="k in USES" :key="k" class="rounded-sm border border-line bg-tile p-3">
        <p class="text-[14px] font-semibold text-text">{{ t(`onboarding.ai.uses.${k}.title`) }}</p>
        <p class="mt-0.5 text-[12.5px] text-muted">{{ t(`onboarding.ai.uses.${k}.text`) }}</p>
      </li>
    </ul>
    <p class="mb-3 text-[12.5px] text-muted">{{ t('onboarding.ai.safety') }}</p>
    <button type="button" class="btn-secondary" :disabled="!can('settings.global')" @click="$emit('setup-ai')">{{ t('onboarding.ai.setup') }}</button>
    <p v-if="!can('settings.global')" class="mt-2 text-[12.5px] text-faint">{{ t('onboarding.ai.adminOnly') }}</p>
  </OnboardingStepFrame>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import OnboardingStepFrame from './OnboardingStepFrame.vue'
import { useAuth } from '@/composables/useAuth'

defineEmits<{ next: []; back: []; 'setup-ai': [] }>()
const { t } = useI18n()
const { can } = useAuth()
const USES = ['assistant', 'recommendations', 'outside', 'rules'] as const
</script>
