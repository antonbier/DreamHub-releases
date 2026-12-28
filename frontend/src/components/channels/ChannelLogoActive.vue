<!--
  Which logo set the TV shows, and a quiet line when that set lost pictures DreamHub wrote into it
  (docs/CHANNEL_PROGRESS.md, R5). Nothing here is a warning: no bell, no badge.
-->
<template>
  <div class="mb-3 text-[13.5px]" data-test="logo-active">
    <p v-if="state === 'ready' && info?.set" class="text-text" data-test="logo-active-set">{{ t('channels.logo.active', { set: info.set.name }) }}</p>
    <p v-else-if="state === 'ready'" class="text-muted" data-test="logo-active-none">{{ t('channels.logo.activeNone') }}</p>
    <template v-if="state === 'ready' && info?.set">
      <p class="mt-0.5 text-[12.5px] text-faint">{{ t(`channels.logo.active${cap(info.set.source)}`) }} {{ t('channels.logo.activeVerified') }}</p>
      <p v-if="!info.local" class="mt-0.5 text-[12.5px] text-faint" data-test="logo-remote">{{ t('channels.logo.remote') }}</p>
    </template>
    <p v-if="info && info.local && info.missing > 0" class="mt-1 flex flex-wrap items-center gap-2 text-[12.5px] text-faint" data-test="logo-missing-line">
      {{ t('channels.logo.missing', { n: info.missing }, info.missing) }}
      <button type="button" class="text-accent hover:underline disabled:opacity-60" :disabled="busy" data-test="logo-reapply" @click="reapply">{{ t('channels.logo.reapply') }}</button>
    </p>
    <p v-if="done" class="mt-1 text-[12.5px] text-ok" role="status">{{ done }}</p>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { LogoActive } from '@/api/types'

const { t } = useI18n()
const info = ref<LogoActive | null>(null)
const state = ref<'loading' | 'ready' | 'failed'>('loading')
const busy = ref(false)
const done = ref('')
const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

async function load() {
  try {
    info.value = await api.channels.logoActive()
    state.value = 'ready'
  } catch {
    state.value = 'failed'
  }
}

async function reapply() {
  busy.value = true
  done.value = ''
  try {
    const r = await api.channels.reapplyLogos()
    done.value = t('channels.logo.reapplied', { n: r.written })
    await load()
  } catch {
    // the line stays; the person can try again
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
