<!--
  The onboarding wizard (CONCEPT.md, "Onboarding wizard"). Runs on first
  start (router/index.ts sends an admin here until the box remembers the
  setup, lib/onboarding.ts) and is re-runnable any time from Settings.
  Every step works against real endpoints; nothing here is simulated.
-->
<template>
  <div class="mx-auto flex min-h-full max-w-[680px] flex-col justify-start px-6 pb-6 pt-[12vh] below-md:px-4 below-md:pt-8">
    <div class="mb-6 flex gap-1.5">
      <span
        v-for="(s, i) in STEPS"
        :key="s"
        class="h-1 flex-1 rounded-full"
        :class="i <= step ? 'bg-accent' : 'bg-line'"
      />
    </div>

    <component
      :is="stepComponent"
      @next="next"
      @back="back"
      @skip="next"
      @finish="finish"
      @setup-ai="setupAi"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import OnboardingWelcomeStep from '@/components/onboarding/OnboardingWelcomeStep.vue'
import OnboardingAuthStep from '@/components/onboarding/OnboardingAuthStep.vue'
import OnboardingDeviceStep from '@/components/onboarding/OnboardingDeviceStep.vue'
import OnboardingSecureStep from '@/components/onboarding/OnboardingSecureStep.vue'
import OnboardingAiStep from '@/components/onboarding/OnboardingAiStep.vue'
import OnboardingDoneStep from '@/components/onboarding/OnboardingDoneStep.vue'
import { markSetupDone } from '@/lib/onboarding'

// What DreamHub can do (and the language) → the box (more boxes possible) → who may open it → a secure connection (told of) → AI → done.
// A page that is secure already has no use for the secure-connection step.
const STEPS = (window.isSecureContext ? ['welcome', 'device', 'auth', 'ai', 'done'] : ['welcome', 'device', 'auth', 'secure', 'ai', 'done']) as readonly (keyof typeof COMPONENTS)[]
const COMPONENTS = {
  welcome: OnboardingWelcomeStep,
  device: OnboardingDeviceStep,
  auth: OnboardingAuthStep,
  secure: OnboardingSecureStep,
  ai: OnboardingAiStep,
  done: OnboardingDoneStep,
}

const router = useRouter()
const step = ref(0)
const stepComponent = computed(() => COMPONENTS[STEPS[step.value]])

function next() {
  if (step.value < STEPS.length - 1) step.value++
}
function back() {
  if (step.value > 0) step.value--
}
async function finish() {
  await markSetupDone()
  void router.push('/')
}
// The real AI setup is Settings → AI; the assistant counts as done (it can be run again from Settings).
async function setupAi() {
  await markSetupDone()
  void router.push('/settings/ai')
}
</script>
