<!--
  A phone pairs with the TV (M2, D8 of docs/PLAN_TV_HOME_SHORTCUTS.md). The TV shows a QR code whose address is
  /pair#code=ABCD…: the code is in the fragment, so no server log or Referer header sees it. This page takes it from
  there (or typed by hand), sends it, then waits for the explicit yes on the TV before it gets a session of the TV's
  profile. It is public (no login in front of it): the code is the credential, and it is used up by the claim.
-->
<template>
  <div class="flex min-h-screen w-full items-center justify-center px-4 py-8">
    <section class="w-full max-w-[400px] rounded-lg border border-line bg-tile p-6" aria-live="polite">
      <h1 class="mb-1 text-[21px] font-bold">{{ t('pair.title') }}</h1>

      <form v-if="phase === 'enter' || phase === 'claiming'" @submit.prevent="claim">
        <p class="mb-4 text-[13.5px] text-muted">{{ t('pair.intro') }}</p>
        <label class="mb-3 block">
          <span class="mb-1 block text-[13px] text-muted">{{ t('pair.code') }}</span>
          <input
            v-model="code"
            type="text"
            inputmode="text"
            autocomplete="off"
            autocapitalize="characters"
            spellcheck="false"
            maxlength="12"
            class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[18px] tracking-widest text-text"
            data-test="code"
          />
        </label>
        <label class="mb-4 block">
          <span class="mb-1 block text-[13px] text-muted">{{ t('pair.name') }}</span>
          <input
            v-model="name"
            type="text"
            autocomplete="off"
            maxlength="40"
            class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
            data-test="name"
          />
        </label>
        <p v-if="error" class="mb-4 text-[13px] text-warn" role="alert">{{ error }}</p>
        <button type="submit" class="btn-primary w-full" :disabled="phase === 'claiming' || clean(code).length < 8">
          {{ phase === 'claiming' ? t('pair.sending') : t('pair.connect') }}
        </button>
      </form>

      <div v-else-if="phase === 'waiting'" data-test="waiting">
        <p class="mb-2 text-[15px]">{{ t('pair.waitingTitle') }}</p>
        <p class="text-[13.5px] text-muted">{{ t('pair.waitingText') }}</p>
      </div>

      <form v-else-if="phase === 'pin'" @submit.prevent="sendPin">
        <p class="mb-4 text-[13.5px] text-muted">{{ t('pair.pinText') }}</p>
        <input
          v-model="pin"
          type="password"
          inputmode="numeric"
          autocomplete="off"
          class="mb-4 w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[16px] text-text"
          :aria-label="t('pair.pin')"
          data-test="pin"
        />
        <p v-if="error" class="mb-4 text-[13px] text-warn" role="alert">{{ error }}</p>
        <button type="submit" class="btn-primary w-full" :disabled="!pin">{{ t('pair.pinSubmit') }}</button>
      </form>

      <div v-else-if="phase === 'done'" data-test="done">
        <p class="text-[15px]">{{ t('pair.done', { name: profileName }) }}</p>
      </div>

      <div v-else data-test="ended">
        <p class="mb-4 text-[13.5px]" role="alert">{{ endText }}</p>
        <button type="button" class="btn-secondary w-full" @click="again">{{ t('pair.again') }}</button>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import { setProfileToken } from '@/api/authState'
import { routerBase } from '@/lib/box'

type Phase = 'enter' | 'claiming' | 'waiting' | 'pin' | 'done' | 'denied' | 'expired' | 'failed'

const { t } = useI18n()
const POLL_MS = 2000
const GIVE_UP_MS = 4 * 60 * 1000 // the TV keeps a request for 3 minutes; past 4 nothing can come any more

const phase = ref<Phase>('enter')
const code = ref('')
const name = ref('')
const pin = ref('')
const error = ref('')
const profileName = ref('')
let id = ''
let secret = ''
let timer: ReturnType<typeof setTimeout> | undefined
let startedAt = 0
let gone = false

// The code as the TV shows it (ABCD-EFGH) or as the QR carries it: letters and digits only, upper case.
const clean = (s: string) => s.toUpperCase().replace(/[^A-Z0-9]/g, '')

onMounted(() => {
  const m = /(?:^|[#&])code=([^&]*)/.exec(window.location.hash)
  if (m) {
    try {
      code.value = clean(decodeURIComponent(m[1]))
    } catch {
      code.value = ''
    }
    // The code is single use, but there is no reason to leave it in the address bar, the history or a bookmark.
    window.history.replaceState(null, '', window.location.pathname + window.location.search)
    // A readable code from the QR goes on by itself: the phone's owner already decided by scanning it.
    if (clean(code.value).length >= 8) void claim()
  }
})

onBeforeUnmount(() => {
  gone = true
  if (timer) clearTimeout(timer)
})

function messageFor(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'tv_pair_code_wrong') return t('pair.errorWrong')
    if (err.code === 'tv_pair_locked') return t('pair.errorLocked')
    if (err.code === 'tv_pair_too_many') return t('pair.errorTooMany')
    if (err.code === 'tv_pair_unavailable') return t('pair.errorOff')
    if (err.code === 'pin_wrong') return t('pair.errorPin')
    if (err.code === 'pin_locked') return t('pair.errorPinLocked')
    if (err.status === 0) return t('pair.errorNetwork')
  }
  return t('pair.errorOther')
}

async function claim() {
  const c = clean(code.value)
  if (c.length < 8 || phase.value === 'claiming') return
  phase.value = 'claiming'
  error.value = ''
  try {
    const r = await api.tvPair.claim(c, name.value.trim() || undefined)
    id = r.id
    secret = r.secret
    startedAt = Date.now()
    phase.value = 'waiting'
    schedule()
  } catch (err) {
    error.value = messageFor(err)
    phase.value = 'enter'
  }
}

function schedule() {
  if (gone) return
  timer = setTimeout(() => void poll(), POLL_MS)
}

async function poll(withPin?: string) {
  if (gone) return
  try {
    const r = await api.tvPair.session(id, secret, withPin)
    if (gone) return
    if (r.state === 'denied' || r.state === 'expired') {
      phase.value = r.state
      return
    }
    if (r.state === 'confirmed') {
      if (r.token) {
        setProfileToken(r.token)
        profileName.value = r.profile?.name ?? ''
        phase.value = 'done'
        // A full load, so no part of the page keeps the state from before the profile; the guard then leads on to the
        // setup wizard for a profile that may run it, or to the start page.
        setTimeout(() => window.location.assign(routerBase || '/'), 1200)
        return
      }
      if (r.pin) {
        phase.value = 'pin'
        return
      }
    }
    if (Date.now() - startedAt > GIVE_UP_MS) {
      phase.value = 'expired'
      return
    }
    schedule()
  } catch (err) {
    if (gone) return
    if (err instanceof ApiError && err.status === 404) {
      phase.value = 'expired'
      return
    }
    if (err instanceof ApiError && (err.code === 'pin_wrong' || err.code === 'pin_locked')) {
      error.value = messageFor(err)
      phase.value = 'pin'
      pin.value = ''
      return
    }
    // A hiccup on the network: try again until the request runs out.
    if (Date.now() - startedAt > GIVE_UP_MS) {
      error.value = messageFor(err)
      phase.value = 'failed'
      return
    }
    schedule()
  }
}

async function sendPin() {
  const p = pin.value
  if (!p) return
  error.value = ''
  await poll(p)
}

function again() {
  if (timer) clearTimeout(timer)
  id = ''
  secret = ''
  pin.value = ''
  error.value = ''
  code.value = ''
  phase.value = 'enter'
}

const endText = computed(() => {
  if (phase.value === 'denied') return t('pair.denied')
  if (phase.value === 'expired') return t('pair.expired')
  return error.value || t('pair.errorOther')
})
</script>
