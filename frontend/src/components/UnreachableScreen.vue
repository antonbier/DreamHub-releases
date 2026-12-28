<!--
  Shown instead of the shell when the very first GET /api/v1/whoami gets no
  answer at all (App.vue, authState.unreachable): the box is off or out of
  reach, or the installed app was opened away from home. Not the login
  form — that would suggest a password problem. Retries by itself when
  the browser comes back online, and every 15 s while it stays open.
-->
<template>
  <div class="flex h-screen w-screen items-center justify-center bg-bg px-4">
    <div class="w-full max-w-[380px] rounded-lg border border-line bg-tile p-6 text-center" role="alert">
      <img src="/icons/icon-192.png" alt="" class="mx-auto mb-4 h-12 w-12 rounded-lg" />
      <h1 class="mb-1 text-[19px] font-bold">{{ t('unreachable.title') }}</h1>
      <p class="mb-5 text-[13.5px] text-muted">{{ hostRefused ? t('unreachable.host') : serverError ? t('unreachable.serverError') : t('unreachable.body') }}</p>
      <p v-if="detail" class="mb-4 break-all font-mono text-[11.5px] text-muted">{{ detail }}</p>
      <button
        type="button"
        class="btn-primary w-full"
        :disabled="retrying"
        @click="retry"
      >
        {{ retrying ? t('unreachable.retrying') : t('unreachable.retry') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const emit = defineEmits<{ retry: [] }>()
const props = defineProps<{ check: () => Promise<void>; detail?: string }>()
const { t } = useI18n()

// 421 host_not_allowed: DreamHub answered, but not to this address (a
// reverse proxy's name, a new IP) — not a box that is off.
const hostRefused = computed(() => /host_not_allowed|\b421\b/.test(props.detail ?? ''))

// An HTTP 5xx: something answered (DreamHub, or a proxy in front of it) with an
// error — the box being off is the wrong thing to suggest.
const serverError = computed(() => /\bHTTP 5\d\d\b/.test(props.detail ?? ''))

const retrying = ref(false)
async function retry() {
  if (retrying.value) return
  retrying.value = true
  try {
    await props.check()
    emit('retry')
  } finally {
    retrying.value = false
  }
}

let timer: number | undefined
onMounted(() => {
  window.addEventListener('online', retry)
  timer = window.setInterval(retry, 15_000)
})
onBeforeUnmount(() => {
  window.removeEventListener('online', retry)
  window.clearInterval(timer)
})
</script>
