<!--
  The profile's own PIN (docs/archive/PROFILES_PLAN.md): every profile can set,
  change or remove it — except an admin's once other profiles exist, which
  the server refuses with profile_admin_pin_required. With a PIN in force the
  current one is asked for first; the other devices are signed out.
-->
<template>
  <section class="rounded-sm border border-line bg-tile p-5">
    <h2 data-fold-title class="mb-1 text-[15.5px] font-semibold">{{ t('profiles.myPin.title') }}</h2>
    <p class="mb-4 text-[13px] text-muted">
      {{ me?.hasPin ? t('profiles.myPin.hasPin') : t('profiles.myPin.noPin') }}
    </p>
    <form class="flex flex-wrap items-end gap-2" @submit.prevent="save(pin)">
      <label v-if="me?.hasPin" class="block">
        <span class="mb-1 block text-[13px] text-muted">{{ t('profiles.myPin.currentPin') }}</span>
        <input
          :value="currentPin"
          type="password"
          inputmode="numeric"
          autocomplete="off"
          data-test="mypin-current"
          @input="currentPin = digitsOnly(($event.target as HTMLInputElement).value)"
          maxlength="8"
          class="w-[160px] rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[14px] text-text"
        />
      </label>
      <label class="block">
        <span class="mb-1 block text-[13px] text-muted">{{ me?.hasPin ? t('profiles.myPin.newPin') : t('profiles.myPin.pin') }}</span>
        <input
          :value="pin"
          type="password"
          inputmode="numeric"
          autocomplete="off"
          data-test="mypin-new"
          @input="pin = digitsOnly(($event.target as HTMLInputElement).value)"
          maxlength="8"
          class="w-[160px] rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[14px] text-text"
        />
      </label>
      <button type="submit" class="btn-primary" :disabled="busy || !/^\d{4,8}$/.test(pin) || (me?.hasPin && currentPin === '')">
        {{ t('profiles.myPin.save') }}
      </button>
      <button v-if="me?.hasPin" type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-muted hover:bg-tile-2 hover:text-text" :disabled="busy || currentPin === ''" @click="save('')">
        {{ t('profiles.myPin.remove') }}
      </button>
    </form>
    <p class="mt-2 text-[12.5px]" :class="hint ? 'text-warn' : 'text-faint'" data-test="mypin-hint">{{ hint || t('profiles.pinFormat') }}</p>
    <p v-if="message" class="mt-2 text-[13px]" :class="failed ? 'text-warn' : 'text-ok'" role="status">{{ message }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { digitsOnly } from '@/lib/pin'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { setProfileToken } from '@/api/authState'
import { profileErrorKey } from './profileErrors'

const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const { me, check } = useAuth()
const pin = ref('')
const currentPin = ref('')
const busy = ref(false)
// Why the save button is still off, in words.
const hint = computed(() => {
  if (me.value?.hasPin && currentPin.value === '') return t('profiles.myPin.needCurrent')
  if (pin.value !== '' && !/^\d{4,8}$/.test(pin.value)) return t('profiles.pinFormat')
  return ''
})
const message = ref('')
const failed = ref(false)

async function save(value: string) {
  busy.value = true
  message.value = ''
  try {
    const res = await api.profiles.setMyPin(value, currentPin.value)
    // The first PIN of a single profile: keep this device signed in.
    if (res?.session) setProfileToken(res.session)
    pin.value = ''
    currentPin.value = ''
    failed.value = false
    message.value = value ? t('profiles.myPin.saved') : t('profiles.myPin.removed')
    // The profile's other devices are signed out; this one stays.
    await check()
    emit('changed')
  } catch (err) {
    failed.value = true
    message.value = t(profileErrorKey(err))
  } finally {
    busy.value = false
  }
}
</script>
