<!--
  "Watch here" (docs/IPTV_REWORK.md §6): an internet channel plays in this
  browser when the stream needs no conversion — HLS, a video file, an audio
  stream. The backend finds out what the address serves and relays it under a
  ticket (the address and any login in it stay on the server); nothing is
  converted. When the browser cannot play it, the panel says why and offers
  the TV. HLS goes to hls.js (loaded only when someone watches), or to the
  browser's own player where it has one and hls.js cannot run.
-->
<template>
  <section class="border-b border-line px-4 py-3" :aria-label="t('iptv.watch.region', { name })">
    <div class="mb-2 flex items-center gap-2">
      <h3 class="min-w-0 grow truncate text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.watch.title') }}</h3>
      <button type="button" class="shrink-0 rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" @click="emit('close')">{{ t('iptv.watch.stop') }}</button>
    </div>
    <p v-if="state === 'loading'" class="text-[13.5px] text-muted" role="status">{{ t('iptv.watch.loading') }}</p>
    <template v-else-if="state === 'no'">
      <p class="text-[13.5px] text-warn" role="alert">{{ t(`iptv.watch.why.${reason}`) }}</p>
      <button v-if="canPlay" type="button" class="mt-2 rounded-sm border border-line px-3 py-1.5 text-[14px] hover:bg-tile-2 disabled:opacity-60" :disabled="busy" @click="emit('tv')">{{ t('iptv.detail.play') }}</button>
    </template>
    <template v-else>
      <audio v-if="kind === 'audio'" ref="mediaEl" class="w-full" controls autoplay :aria-label="t('iptv.watch.player', { name })"></audio>
      <video v-else ref="mediaEl" class="aspect-video w-full rounded-sm bg-black" controls autoplay playsinline :aria-label="t('iptv.watch.player', { name })"></video>
      <p class="mt-2 text-[12.5px] text-faint">{{ t('iptv.watch.note') }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'

const props = defineProps<{ provider: string; channel: string; name: string; canPlay: boolean; busy?: boolean }>()
const emit = defineEmits<{ close: []; tv: [] }>()

const { t } = useI18n()
const state = ref<'loading' | 'playing' | 'no'>('loading')
const reason = ref('error')
const kind = ref('video')
const mediaEl = ref<HTMLMediaElement | null>(null)

interface HlsHandle {
  loadSource(url: string): void
  attachMedia(el: HTMLMediaElement): void
  on(event: string, cb: (event: string, data: { fatal?: boolean }) => void): void
  destroy(): void
}
let hls: HlsHandle | null = null
let gone = false

function fail(why: string) {
  teardown()
  reason.value = why
  state.value = 'no'
}

function teardown() {
  hls?.destroy()
  hls = null
  const el = mediaEl.value
  if (el) {
    el.pause()
    el.removeAttribute('src')
    el.load()
  }
}

async function start() {
  let res
  try {
    res = await api.netcast.watchStream(props.provider, props.channel)
  } catch {
    if (!gone) fail('error')
    return
  }
  if (gone) return
  if (!res.playable || !res.url) return fail(res.why ?? 'error')
  kind.value = res.kind ?? 'video'
  state.value = 'playing'
  await nextTick()
  const el = mediaEl.value
  if (!el) return
  el.addEventListener('error', () => fail('playback'))
  if (res.kind === 'hls') {
    const { default: Hls } = await import('hls.js')
    if (gone) return
    if (Hls.isSupported()) {
      const h = new Hls() as unknown as HlsHandle
      hls = h
      h.on('hlsError', (_e, data) => {
        if (data.fatal) fail('playback')
      })
      h.loadSource(res.url)
      h.attachMedia(el)
    } else if (el.canPlayType('application/vnd.apple.mpegurl')) {
      el.src = res.url
    } else {
      return fail('browser')
    }
  } else {
    el.src = res.url
  }
  void el.play().catch(() => {}) // a browser may wait for a tap; the controls are there
}

onMounted(() => void start())
onBeforeUnmount(() => {
  gone = true
  teardown()
})
</script>
