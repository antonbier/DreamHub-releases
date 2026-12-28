<!--
  What a click on a channel's name does (docs/design/guide-layout-mock.html,
  variant A): it opens a small panel with the channel's name and what runs now
  and three choices — switch the box's TV (ControlHub's zap), watch here
  (StreamHub), the channel's programme (the "Channel" view) — so a stray tap
  never changes what the TV shows. The panel is teleported to the page and
  placed under the button, because the grid scrolls and would clip it. Esc or
  a click outside closes it and focus returns to the button.
-->
<template>
  <button ref="trigger" type="button" :class="triggerClass" aria-haspopup="dialog" :aria-expanded="open" @click="toggle">
    <slot />
    <Icon name="chevron-down" :size="14" class="shrink-0 text-faint" aria-hidden="true" data-test="channel-actions-chevron" />
  </button>
  <Teleport to="body">
    <div
      v-if="open"
      ref="panel"
      role="dialog"
      :aria-label="channel.serviceName"
      class="fixed z-50 w-72 rounded-md border border-line bg-tile-2 p-2 shadow-lg"
      :style="{ top: pos.top + 'px', insetInlineStart: pos.left + 'px' }"
      @keydown.esc.stop="close"
    >
      <h3 class="px-2 pt-1 text-[15px] font-semibold text-text">{{ channel.serviceName }}</h3>
      <p v-if="nowTitle" class="px-2 pb-1 text-[13px] text-muted">{{ t('guide.channelActions.runsNow', { title: nowTitle }) }}</p>
      <button type="button" class="block w-full rounded-sm px-2 py-2 text-start hover:bg-tile" :disabled="zapping" @click="zap">
        <span class="block text-[14.5px] text-text">{{ t('guide.channelActions.zap') }}</span>
        <span class="block text-[12.5px] text-muted">{{ t('guide.channelActions.zapHint') }}</span>
      </button>
      <RouterLink v-if="streamHubOn && !isInternetChannel(channel.serviceReference)" :to="{ path: '/stream', query: { ref: channel.serviceReference } }" class="block rounded-sm px-2 py-2 hover:bg-tile" @click="close">
        <span class="block text-[14.5px] text-text">{{ t('guide.channelActions.watch') }}</span>
        <span class="block text-[12.5px] text-muted">{{ t('guide.channelActions.watchHint') }}</span>
      </RouterLink>
      <button v-if="showProgramme" type="button" class="block w-full rounded-sm px-2 py-2 text-start hover:bg-tile" @click="programme">
        <span class="block text-[14.5px] text-text">{{ t('guide.channelActions.programme') }}</span>
        <span class="block text-[12.5px] text-muted">{{ t('guide.channelActions.programmeHint') }}</span>
      </button>
      <p v-if="zapped" class="px-2 pt-1 text-[13px] text-ok" role="status">{{ t('guide.switchedNow') }}</p>
      <p v-if="zapError" class="px-2 pt-1 text-[13px] text-warn" role="alert">{{ zapError }}</p>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/Icon.vue'
import { api } from '@/api/client'
import { isInternetChannel } from '@/lib/internetChannel'
import { usePlanError } from '@/composables/usePlanError'
import { useNavigationStore } from '@/stores/navigation'

const props = defineProps<{
  channel: { serviceReference: string; serviceName: string }
  nowTitle?: string
  showProgramme?: boolean
  triggerClass?: string
}>()
const emit = defineEmits<{ programme: [] }>()

const { t } = useI18n()
const { planErrorMessage } = usePlanError()
const navigation = useNavigationStore()
const streamHubOn = computed(() => {
  const h = navigation.navigation?.sections.flatMap((x) => x.items).find((i) => i.id === 'stream')
  return !!h && h.status !== 'unavailable'
})

const open = ref(false)
const trigger = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const pos = ref({ top: 0, left: 0 })
const zapping = ref(false)
const zapped = ref(false)
const zapError = ref('')

async function toggle() {
  if (open.value) return close()
  zapped.value = false
  zapError.value = ''
  const r = trigger.value!.getBoundingClientRect()
  const rtl = getComputedStyle(trigger.value!).direction === 'rtl'
  // 288 px wide (w-72); keep it inside the window either way.
  const left = rtl ? r.right - 288 : r.left
  pos.value = { top: Math.min(r.bottom + 4, window.innerHeight - 260), left: Math.max(8, Math.min(left, window.innerWidth - 296)) }
  open.value = true
  await nextTick()
  panel.value?.querySelector<HTMLElement>('button, a')?.focus()
}
function close() {
  open.value = false
  trigger.value?.focus()
}
function onDocClick(e: MouseEvent) {
  const el = e.target as Node
  if (!panel.value?.contains(el) && !trigger.value?.contains(el)) open.value = false
}
watch(open, (v) => {
  if (v) document.addEventListener('click', onDocClick, true)
  else document.removeEventListener('click', onDocClick, true)
})
onBeforeUnmount(() => document.removeEventListener('click', onDocClick, true))

async function zap() {
  zapping.value = true
  zapError.value = ''
  try {
    await api.control.zap(props.channel.serviceReference)
    zapped.value = true
  } catch (err) {
    zapError.value = planErrorMessage(err)
  } finally {
    zapping.value = false
  }
}
function programme() {
  open.value = false
  emit('programme')
}
</script>
