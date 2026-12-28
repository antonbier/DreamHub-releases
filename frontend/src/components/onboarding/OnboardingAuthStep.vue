<template>
  <OnboardingStepFrame
    :title="t('onboarding.auth.title')"
    :subtitle="t('onboarding.auth.subtitle')"
    show-back
    :busy="saving"
    :error="error"
    @next="save"
    @back="$emit('back')"
  >
    <div class="mb-4 flex items-center justify-between gap-4">
      <span id="auth-enabled-label" class="text-[14px] text-text">{{ t('settings.auth.enabled') }}</span>
      <button
        type="button"
        role="switch"
        aria-labelledby="auth-enabled-label"
        :aria-checked="enabled"
        :disabled="saving"
        class="flex h-6 w-10 shrink-0 items-center rounded-full border p-0.5 transition-colors"
        :class="enabled ? 'border-accent bg-accent justify-end' : 'border-line bg-field justify-start'"
        @click="() => { touched = true; enabled = !enabled }"
      >
        <span class="h-4.5 w-4.5 rounded-full shadow-sm" :class="enabled ? 'bg-bg' : 'bg-muted'" />
      </button>
    </div>

    <p v-if="wasOn" class="mb-4 rounded-sm border border-line bg-tile px-3 py-2 text-[12.5px] text-muted">{{ t('onboarding.auth.alreadyOn') }}</p>
    <p class="mb-4 rounded-sm border border-line bg-tile px-3 py-2 text-[12.5px] text-muted">{{ t('onboarding.auth.profiles') }}</p>

    <div v-if="enabled" class="flex flex-col gap-3">
      <label class="block">
        <span class="mb-1 block text-[13px] text-muted">{{ t('settings.auth.username') }}</span>
        <input v-model="username" type="text" :disabled="saving" @input="touched = true" autocomplete="username" class="w-full max-w-[320px] rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
      </label>
      <label class="block">
        <span class="mb-1 block text-[13px] text-muted">{{ t('settings.auth.password') }}</span>
        <input v-model="password" type="password" :disabled="saving" @input="touched = true" autocomplete="new-password" class="w-full max-w-[320px] rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
      </label>
    </div>
  </OnboardingStepFrame>
</template>

<script setup lang="ts">
import { useFriendlyError } from '@/composables/useFriendlyError'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import OnboardingStepFrame from './OnboardingStepFrame.vue'
import { api, ApiError } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { useSettingsText } from '@/composables/useSettingsText'

const emit = defineEmits<{ next: []; back: [] }>()
const { t } = useI18n()
const { friendly } = useFriendlyError()
const { login } = useAuth()
const { fieldError } = useSettingsText()

const enabled = ref(false)
// What the box already has: a sign-in that is on stays on unless the person switches it off here. Asked once; if the box
// does not answer, nothing is assumed and nothing is ever switched off by this step.
const wasOn = ref(false)
const unknown = ref(false) // a save's result is not known and the box could not be asked: nothing is skipped until it is
const originalUsername = ref('')
const username = ref('')
const password = ref('')
const saving = ref(false)
const error = ref('')

onMounted(async () => {
  try {
    const view = await api.settings.get()
    const field = (key: string) => view.sections.flatMap((s) => s.fields).find((f) => f.key === key)
    // The person already worked on this step before the box answered: the answer is not used at all, so that a switch that was
    // never seen on can not be "switched off" by it afterwards. (Only what they set themselves is saved.)
    if (!touched.value && field('auth.enabled')?.value === true) {
      wasOn.value = true
      originalUsername.value = String(field('auth.username')?.value ?? '')
      enabled.value = true
      username.value = originalUsername.value
    }
  } catch {
    // not asked: the step behaves as for a box without a sign-in, and writes nothing unless the person sets one
  }
})

const touched = ref(false) // the person changed the switch or a field before the box answered

// After a save whose result is not known (an error can come back after the box saved, or the answer is lost) the step goes on from
// what the box says now, not from what it remembers; if it cannot be asked, nothing is trusted: the "unchanged" shortcut is off,
// so the person has to type credentials again instead of leaving with a sign-in that may be off.
async function reload() {
  try {
    const view = await api.settings.get()
    unknown.value = false
    const field = (key: string) => view.sections.flatMap((s) => s.fields).find((f) => f.key === key)
    const on = field('auth.enabled')?.value === true
    wasOn.value = on
    enabled.value = on
    originalUsername.value = on ? String(field('auth.username')?.value ?? '') : ''
    if (on) username.value = originalUsername.value
  } catch {
    unknown.value = true
  }
}

// One save at a time, and the whole of it (also the asking of the box in between) is locked: no second Next, no Back, no edits.
async function save() {
  if (saving.value) return
  saving.value = true
  try {
    await doSave()
  } finally {
    saving.value = false
  }
}

async function doSave() {
  error.value = ''
  if (unknown.value) {
    // An earlier save ended in an error and the box could not be asked since: ask now, and stay if it still cannot be. What the
    // person wants (the switch as they set it) is kept; only the knowledge of what the box has is renewed.
    const wanted = enabled.value
    const wantedUser = username.value
    await reload()
    username.value = wantedUser // what was typed stays; only what the box has is renewed
    if (unknown.value) {
      error.value = t('onboarding.auth.saveFailed')
      return
    }
    enabled.value = wanted
  }
  if (!enabled.value) {
    // Only a sign-in that was on and that the person switched off is written; a box without one is left as it is.
    if (wasOn.value) {
      try {
        await api.settings.update({ 'auth.enabled': false })
      } catch {
        // Said, and the step stays: going on would look as if the sign-in were off while it is still on.
        error.value = t('onboarding.auth.saveFailed')
        const wanted = enabled.value
        const wantedUser = username.value
        await reload()
        enabled.value = wanted
        username.value = wantedUser
        return
      }
    }
    emit('next')
    return
  }
  if (wasOn.value && password.value === '') {
    // Already on and no new password typed: nothing to change, unless the user name was edited (it needs a password with it).
    if (username.value !== originalUsername.value) {
      error.value = t('onboarding.auth.needPassword')
      return
    }
    emit('next')
    return
  }

  // What is sent is what is logged in with: the fields are locked while saving, and this copy would hold even if they were not.
  const sentUser = username.value
  const sentPassword = password.value
  try {
    await api.settings.update({
      'auth.enabled': true,
      'auth.username': sentUser,
      'auth.password': sentPassword,
    })
    // Adopt the credentials we just set so the rest of this session (and
    // the rest of the wizard) doesn't immediately lock itself out.
    const result = await login(sentUser, sentPassword)
    if (!result.ok) {
      error.value = t('login.errorWrong')
      return
    }
    emit('next')
  } catch (err) {
    // A refused value (validation) saved nothing: the fields stay as they were typed. Any other failure may have been saved
    // anyway: the step goes on from what the box says.
    if (!(err instanceof ApiError && err.details)) {
      // The box is asked again to know what it has now; what the person wants (the switch, the typed user name) stays, so a
      // second Next tries again instead of leaving with the sign-in off.
      const wanted = enabled.value
      await reload()
      enabled.value = wanted
      username.value = sentUser
    }
    if (err instanceof ApiError && err.details) {
      const first = Object.values(err.details)[0]
      error.value = first ? fieldError(first) : friendly(err).text
    } else {
      error.value = friendly(err).text
    }
  }
}
</script>
