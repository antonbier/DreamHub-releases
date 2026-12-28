<!--
  The first page of the setup assistant: the language, then what DreamHub can
  do, as the tasks a household has, with the state of each on this box
  (src/lib/hubCards.ts). Nothing is set up here; it is the map that was missing.
-->
<template>
  <OnboardingStepFrame :title="t('onboarding.welcome.title')" :subtitle="t('onboarding.welcome.subtitle')" @next="$emit('next')">
    <div class="mb-5 flex flex-wrap items-center gap-2" role="group" :aria-label="t('onboarding.language.title')">
      <button
        v-for="l in SUPPORTED_LOCALES"
        :key="l"
        type="button"
        class="rounded-sm border px-3 py-1.5 text-[13.5px]"
        :class="preferences.language === l ? 'border-accent bg-tile-2 text-text' : 'border-line text-muted hover:bg-tile-2'"
        :aria-pressed="preferences.language === l"
        @click="preferences.setLanguage(l)"
      >
        {{ LOCALE_NAMES[l] }}
      </button>
    </div>

    <h2 class="mb-2 text-[14.5px] font-semibold">{{ t('onboarding.welcome.can') }}</h2>
    <ul class="grid grid-cols-2 gap-2 below-md:grid-cols-1">
      <li v-for="c in cards" :key="c.card.id" class="flex gap-3 rounded-sm border border-line bg-tile p-3">
        <Icon :name="c.card.icon" :size="20" class="mt-0.5 shrink-0 text-muted" />
        <div class="min-w-0">
          <p class="text-[14px] font-semibold text-text">{{ t(`onboarding.cards.${c.card.id}.title`) }}</p>
          <p class="mt-0.5 text-[12.5px] text-muted">{{ t(`onboarding.cards.${c.card.id}.text`) }}</p>
          <p v-if="c.state" class="mt-1.5 text-[12px]" :class="STATE_CLASS[c.state]" :data-state="c.state">{{ t(`onboarding.state.${c.state}`) }}</p>
        </div>
      </li>
    </ul>
    <p class="mt-3 text-[12.5px] text-faint">{{ t('onboarding.welcome.later') }}</p>
    <button type="button" class="mt-2 text-[13px] text-accent hover:underline" @click="help.open('whats-where')">{{ t('onboarding.welcome.openHelp') }}</button>
  </OnboardingStepFrame>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import OnboardingStepFrame from './OnboardingStepFrame.vue'
import { LOCALE_NAMES, SUPPORTED_LOCALES } from '@/i18n'
import { CARDS, cardState, type CardState } from '@/lib/hubCards'
import { useHelp } from '@/composables/useHelp'
import { useNavigationStore } from '@/stores/navigation'
import { usePreferencesStore } from '@/stores/preferences'

defineEmits<{ next: [] }>()
const { t } = useI18n()
const help = useHelp()
const preferences = usePreferencesStore()
const navigation = useNavigationStore()

const STATE_CLASS: Record<CardState, string> = { ready: 'text-ok', notSetUp: 'text-faint', problem: 'text-warn', absent: 'text-faint' }
const cards = computed(() => CARDS.map((card) => ({ card, state: cardState(card, navigation.navigation) })))
</script>
