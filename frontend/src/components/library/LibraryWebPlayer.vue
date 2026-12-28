<!--
  Plays a server's file in the browser (U4): DreamHub passes the file on
  (Range works, so seeking does); nothing is converted. Whether picture and
  sound work depends on the browser and the file (MKV with H.264 and AAC
  usually does, other codecs may not), so a file the browser refuses says so
  and points to the TV.
-->
<template>
  <div class="mt-3 max-w-[900px] rounded-lg border border-line bg-tile p-3" data-testid="web-player">
    <div class="mb-2 flex items-center justify-between gap-2">
      <span class="truncate text-[14px] font-medium">{{ title }}</span>
      <button type="button" class="rounded-md border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" data-testid="web-player-close" @click="emit('close')">{{ t('library.webPlay.close') }}</button>
    </div>
    <video ref="video" class="w-full rounded-sm bg-black" controls autoplay playsinline :src="url" @loadedmetadata="seek" @error="failed = true" />
    <p v-if="failed" class="mt-2 text-[13.5px] text-warn" role="alert" data-testid="web-player-failed">{{ t('library.webPlay.failed') }}</p>
    <p v-else class="mt-2 text-[12.5px] text-faint">{{ t('library.webPlay.note') }}</p>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ url: string; title: string; startMs?: number }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const video = ref<HTMLVideoElement | null>(null)
const failed = ref(false)

function seek() {
  if (video.value && props.startMs && props.startMs > 0) video.value.currentTime = props.startMs / 1000
}
</script>
