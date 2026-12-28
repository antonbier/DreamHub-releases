<!--
  Under General (SettingsView.vue): the box's own HTTPS port and the CA to
  trust once per device (docs/PLAN_LIVE_TV.md, L5/L6). Only text and a
  download — no detection of the system; the steps for each are folded.
-->
<template>
  <section id="secure" class="scroll-mt-4 rounded-sm border border-line bg-tile p-5">
    <h2 data-fold-title class="mb-1 text-[15.5px] font-semibold">{{ t('settings.secure.title') }}</h2>
    <p v-if="window_.isSecureContext" class="text-[13px] text-muted">{{ t('settings.secure.already') }}</p>
    <p v-else-if="failed" class="text-[13px] text-muted">{{ t('settings.secure.failed') }}</p>
    <p v-else-if="!info" class="text-[13px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="!info.enabled" class="text-[13px] text-muted">{{ t('settings.secure.off') }}</p>
    <p v-else-if="!info.ready || !info.ca" class="text-[13px] text-muted">{{ t('settings.secure.waiting') }}</p>
    <template v-else>
      <p class="text-[13px] text-muted">{{ t('settings.secure.why') }}</p>
      <ol class="mt-3 list-decimal space-y-1 ps-5 text-[13px] text-muted">
        <li>{{ t('settings.secure.step1') }}</li>
        <li>{{ t('settings.secure.step2') }}</li>
        <li>{{ t('settings.secure.step3') }}</li>
      </ol>
      <div class="mt-3 flex flex-wrap items-center gap-3">
        <a href="/api/v1/tls/ca.crt" download="DreamHub-CA.crt" class="btn-primary">{{ t('settings.secure.download') }}</a>
        <a :href="address" class="text-[13.5px] text-accent hover:underline">{{ t('settings.secure.open') }}</a>
      </div>
      <p class="mt-3 text-[12.5px] text-faint">{{ t('settings.secure.fingerprint') }}</p>
      <p class="font-mono text-[11.5px] break-all text-muted">{{ info.ca.fingerprint }}</p>
      <div class="mt-3 space-y-1">
        <details v-for="s in SYSTEMS" :key="s" class="rounded-sm border border-line-soft bg-field px-3 py-2">
          <summary class="cursor-pointer text-[13px] font-semibold text-text">{{ t(`settings.secure.systems.${s}.title`) }}</summary>
          <p class="mt-1.5 whitespace-pre-line text-[12.5px] text-muted">{{ t(`settings.secure.systems.${s}.steps`) }}</p>
        </details>
      </div>
      <p class="mt-3 text-[12.5px] text-faint">{{ t('settings.secure.scope') }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { secureAddress } from '@/lib/secureAddress'
import type { TlsInfo } from '@/api/types'

const { t } = useI18n()
const window_ = window
const SYSTEMS = ['ios', 'android', 'mac', 'windows', 'firefox'] as const
const info = ref<TlsInfo | null>(null)
const failed = ref(false)
const address = computed(() => secureAddress(window.location, info.value?.port ?? '8766'))

onMounted(async () => {
  try {
    info.value = await api.tls()
  } catch {
    failed.value = true
  }
})
</script>
