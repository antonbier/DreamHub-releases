<!--
  Simple view → Remote (docs/SIMPLEVIEW_PLAN.md, E2): a few large buttons and
  nothing else — volume, pause and go on, a short jump back and a longer one
  forward, back to the live picture, and the way out of what is on the screen.
  The jumps are the movie player's number keys, which take the box's own steps
  (ARCHITECTURE.md, "Jumping and marks"). Power asks first while a timer is
  recording, as the normal remote does.
-->
<template>
  <div class="mx-auto max-w-2xl px-4 pb-8 pt-4">
    <h1 class="text-[24px] font-semibold">{{ t('easy.remote.title') }}</h1>

    <div class="mt-4 grid grid-cols-3 gap-3">
      <button v-for="b in volume" :key="b.label" type="button" :class="big" :aria-label="t(b.label)" @click="send(b.code)">
        <Icon :name="b.icon" :size="34" />
        <span>{{ t(b.label) }}</span>
      </button>
    </div>

    <div class="mt-3 grid grid-cols-2 gap-3">
      <button v-for="b in channel" :key="b.label" type="button" :class="big" @click="send(b.code)">
        <Icon :name="b.icon" :size="34" />
        <span>{{ t(b.label) }}</span>
      </button>
    </div>

    <div class="mt-3 grid grid-cols-3 gap-3">
      <button v-for="b in playback" :key="b.label" type="button" :class="big" @click="send(b.code)">
        <Icon :name="b.icon" :size="34" />
        <span>{{ t(b.label) }}</span>
      </button>
      <!-- Ends a film and answers the box's "Stop playing?" question itself. -->
      <button type="button" :class="big" :disabled="remote.stopping" @click="remote.stopPlayback()">
        <Icon name="stop" :size="34" />
        <span>{{ t('easy.remote.stop') }}</span>
        <span class="text-[14px] font-normal text-muted">{{ t('easy.remote.stopHint') }}</span>
      </button>
    </div>

    <div class="mt-3 grid grid-cols-2 gap-3">
      <button v-for="b in jumps" :key="b.label" type="button" :class="big" @click="send(b.code)">
        <Icon :name="b.icon" :size="34" />
        <span>{{ t(b.label) }}</span>
        <span class="text-[14px] font-normal text-muted">{{ t(b.hint) }}</span>
      </button>
      <!-- Only a recording with marked ad breaks has marks to jump to; on another one the key does nothing. -->
      <button type="button" :class="big" class="col-span-2" @click="send(KEY.NEXT_MARK)">
        <Icon name="fast-forward" :size="34" />
        <span>{{ t('easy.remote.nextMark') }}</span>
        <span class="text-[14px] font-normal text-muted">{{ t('easy.remote.nextMarkHint') }}</span>
      </button>
    </div>

    <div class="mt-3 grid grid-cols-2 gap-3">
      <button v-for="b in screen" :key="b.label" type="button" :class="big" @click="send(b.code)">
        <Icon :name="b.icon" :size="34" />
        <span>{{ t(b.label) }}</span>
      </button>
    </div>

    <button type="button" :class="[big, 'mt-6 w-full text-onair']" @click="power">
      <Icon name="power" :size="34" />
      <span>{{ t('easy.remote.power') }}</span>
    </button>

    <div v-if="confirmPower" class="mt-3 rounded-sm border border-line bg-tile p-4" role="alertdialog" :aria-label="t('easy.remote.recordingTitle')">
      <p class="text-[17px]">{{ t('easy.remote.recordingAsk') }}</p>
      <div class="mt-3 flex gap-3">
        <button ref="keepOn" type="button" class="btn-primary min-h-14 flex-1 text-[17px]" @click="confirmPower = false">{{ t('easy.remote.keepOn') }}</button>
        <button type="button" class="btn-secondary min-h-14 flex-1 text-[17px]" @click="powerOff">{{ t('easy.remote.switchOff') }}</button>
      </div>
    </div>

    <!-- A sign that the key went out: read out politely, gone after a moment. -->
    <p class="mt-4 min-h-[1.5em] text-[16px] text-ok" aria-live="polite" data-test="key-sent">{{ sentShown && !errorText ? t('easy.remote.sent') : '' }}</p>
    <p class="min-h-[1.5em] text-[16px] text-warn" role="alert">{{ errorText }}</p>
  </div>
</template>

<script setup lang="ts">
import { announceTvChange } from '@/lib/tvChange'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import { usePlanError } from '@/composables/usePlanError'
import { KEY } from '@/lib/remoteKeys'
import { useRemoteStore } from '@/stores/remote'

const { t } = useI18n()
const remote = useRemoteStore()
const { planErrorMessage } = usePlanError()

const big =
  'flex min-h-24 flex-col items-center justify-center gap-1 rounded-sm border border-line bg-tile px-3 py-3 text-[18px] font-semibold text-text active:scale-95 hover:bg-tile-2 motion-reduce:transition-none'

const volume = [
  { code: KEY.VOLUME_DOWN, icon: 'volume-down', label: 'easy.remote.quieter' },
  { code: KEY.MUTE, icon: 'mute', label: 'easy.remote.mute' },
  { code: KEY.VOLUME_UP, icon: 'volume-up', label: 'easy.remote.louder' },
]
// The same keys as the physical remote's channel rocker. In the box's infobar they
// may open the channel list instead of switching at once (ARCHITECTURE.md, "Remote
// keys the box handles"); not tried on the box yet.
const channel = [
  { code: KEY.CHANNEL_DOWN, icon: 'chevron-down', label: 'easy.remote.channelDown' },
  { code: KEY.CHANNEL_UP, icon: 'chevron-up', label: 'easy.remote.channelUp' },
]
const playback = [
  { code: KEY.PAUSE, icon: 'pause', label: 'easy.remote.pause' },
  { code: KEY.PLAY, icon: 'play', label: 'easy.remote.play' },
]
// The box's own steps for these keys: 15 s back, 60 s forward unless it was changed.
const jumps = [
  { code: KEY.JUMP_BACK, icon: 'rewind', label: 'easy.remote.back', hint: 'easy.remote.backHint' },
  { code: KEY.JUMP_FORWARD, icon: 'fast-forward', label: 'easy.remote.forward', hint: 'easy.remote.forwardHint' },
]
const screen = [
  { code: KEY.TV, icon: 'stream', label: 'easy.remote.live' },
  { code: KEY.EXIT, icon: 'back', label: 'easy.remote.exit' },
]

const errorText = computed(() => (remote.lastError ? planErrorMessage(remote.lastError) : ''))
const send = (code: number) => void remote.sendKey(code).then(announceTvChange)
// "Sent" for a second and a half after each key that went out.
const sentShown = ref(false)
let sentTimer: ReturnType<typeof setTimeout> | undefined
watch(
  () => remote.keysSent,
  () => {
    sentShown.value = true
    clearTimeout(sentTimer)
    sentTimer = setTimeout(() => (sentShown.value = false), 1500)
  },
)
onBeforeUnmount(() => clearTimeout(sentTimer))

const confirmPower = ref(false)
const keepOn = ref<HTMLButtonElement | null>(null)
// Putting the box to standby stops a recording, so ask first when one runs.
async function power() {
  await remote.loadPower()
  if (remote.inStandby) return void remote.sendKey(KEY.POWER)
  let recording = false
  try {
    recording = (await api.timers()).timers.some((x) => x.state === 2 && !x.disabled)
  } catch {
    // Cannot tell: do not stand in the way of the key.
  }
  if (!recording) return void remote.sendKey(KEY.POWER)
  confirmPower.value = true
  await nextTick()
  keepOn.value?.focus()
}
function powerOff() {
  confirmPower.value = false
  void remote.sendKey(KEY.POWER)
}
</script>
