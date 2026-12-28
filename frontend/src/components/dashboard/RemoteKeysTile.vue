<!--
  Opt-in tile "Remote": the keys used most (volume, mute, channel, exit), so
  the box can be handled from the start page. The same keys as the simple
  view's remote (POST /api/v1/control/key through the remote store).
-->
<template>
  <div class="grid grid-cols-4 gap-2">
    <button v-for="b in keys" :key="b.label" type="button" class="btn-secondary min-h-11 px-0 text-[13px]" :aria-label="t(b.label)" :title="t(b.label)" @click="remote.sendKey(b.code)">
      <Icon :name="b.icon" :size="18" />
    </button>
  </div>
  <p v-if="remote.lastError" class="mt-2 text-[12.5px] text-warn" role="alert">{{ planErrorMessage(remote.lastError) }}</p>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import { usePlanError } from '@/composables/usePlanError'
import { KEY } from '@/lib/remoteKeys'
import { useRemoteStore } from '@/stores/remote'

const { t } = useI18n()
const { planErrorMessage } = usePlanError()
const remote = useRemoteStore()
const keys = [
  { code: KEY.VOLUME_DOWN, icon: 'volume-down', label: 'easy.remote.quieter' },
  { code: KEY.MUTE, icon: 'mute', label: 'easy.remote.mute' },
  { code: KEY.VOLUME_UP, icon: 'volume-up', label: 'easy.remote.louder' },
  { code: KEY.CHANNEL_DOWN, icon: 'chevron-down', label: 'easy.remote.channelDown' },
  { code: KEY.EXIT, icon: 'back', label: 'easy.remote.exit' },
  { code: KEY.CHANNEL_UP, icon: 'chevron-up', label: 'easy.remote.channelUp' },
  { code: KEY.PREVIOUS_MARK, icon: 'rewind', label: 'easy.remote.previousMark' },
  { code: KEY.NEXT_MARK, icon: 'fast-forward', label: 'easy.remote.nextMark' },
]
</script>
