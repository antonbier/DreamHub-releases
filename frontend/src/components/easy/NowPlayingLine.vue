<!--
  A thin line at the top of every page of the simple view (docs/SIMPLEVIEW_PLAN.md):
  what the TV is doing, so the person sees it before pressing anything — "Playing: X",
  "Live: channel", or "The box is in standby" with a button to switch it on.
  Asked every ten seconds while the page is visible; a box that does not
  answer is said in a sentence, not hidden.
-->
<template>
  <div class="flex min-h-12 items-center gap-3 border-b border-line-soft bg-tile px-4 py-2 text-[16px]" role="status" aria-live="polite">
    <span class="min-w-0 flex-1 truncate" :class="state === 'off' ? 'text-warn' : 'text-text'">{{ text }}</span>
    <button v-if="state === 'standby'" type="button" class="btn-primary min-h-10 shrink-0 px-4" :disabled="busy" @click="wake">
      {{ t('easy.now.wake') }}
    </button>
    <!-- What plays from a file can be ended here, from any page of the simple view. -->
    <button v-if="state === 'recording'" type="button" class="btn-secondary min-h-11 min-w-16 shrink-0 gap-1.5 px-4" :disabled="remote.stopping" :aria-label="t('easy.now.stopLabel')" @click="stop">
      <Icon name="stop" :size="18" />
      {{ t('easy.now.stop') }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import { KEY } from '@/lib/remoteKeys'
import { titleFromFileName } from '@/lib/titles'
import { useRemoteStore } from '@/stores/remote'
import { onTvChange } from '@/lib/tvChange'
import type { CurrentService } from '@/api/types'

const { t } = useI18n()
const remote = useRemoteStore()
const cur = ref<CurrentService | null>(null)
const reached = ref(true)
const busy = ref(false)
let timer: ReturnType<typeof setInterval> | undefined

async function load() {
  if (document.hidden) return
  try {
    cur.value = await api.control.current()
    reached.value = true
  } catch {
    reached.value = false
  }
}

const state = computed<'off' | 'standby' | 'recording' | 'tv' | 'radio' | 'unknown'>(() => {
  if (!reached.value) return 'off'
  if (!cur.value) return 'unknown'
  if (cur.value.inStandby) return 'standby'
  return cur.value.kind
})

const text = computed(() => {
  const name = cur.value?.serviceName ?? ''
  switch (state.value) {
    case 'off':
      return t('easy.now.off')
    case 'standby':
      return t('easy.now.standby')
    case 'recording':
      return t('easy.now.recording', { title: titleFromFileName(name) || t('easy.now.aRecording') })
    case 'radio':
      return t('easy.now.radio', { name })
    case 'tv':
      return t('easy.now.live', { name })
    default:
      return t('common.loading')
  }
})

async function stop() {
  await remote.stopPlayback()
  await load()
}

async function wake() {
  busy.value = true
  try {
    await api.control.sendKey(KEY.POWER)
    await load()
  } catch {
    reached.value = false
  } finally {
    busy.value = false
  }
}

// After an action the box needs a moment before it reports the new service:
// one look at once and one shortly after.
let soon: ReturnType<typeof setTimeout> | undefined
let stopListening = () => {}
function reloadSoon() {
  void load()
  clearTimeout(soon)
  soon = setTimeout(load, 1500)
}

onMounted(() => {
  void load()
  timer = setInterval(load, 10_000)
  stopListening = onTvChange(reloadSoon)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  clearTimeout(soon)
  stopListening()
})
</script>
