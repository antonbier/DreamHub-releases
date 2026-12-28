<!--
  The simple view's shell (docs/SIMPLEVIEW_PLAN.md): no sidebar, no top-bar
  menus — a quiet header with the profile and the way back to the normal
  view, the page, and (with more than one entry) a bottom bar of large
  entries, each an icon and a word. A display choice, not a permission: the
  backend checks what the profile may do on every call.
-->
<template>
  <div class="fixed inset-0 flex flex-col overflow-hidden bg-bg text-text" :style="zoom !== 1 ? { zoom } : undefined">
    <!-- Fixed to the window rather than sized in vh: with a text size above
         normal the shell is zoomed, and it must still fill the window exactly. -->
    <a
      href="#easy-main"
      class="sr-only focus:not-sr-only focus:fixed focus:inset-s-3 focus:top-3 focus:z-50 focus:rounded-sm focus:bg-accent focus:px-3 focus:py-2 focus:text-[16px] focus:font-semibold focus:text-bg"
      @click.prevent="mainEl?.focus()"
    >
      {{ t('app.skipToContent') }}
    </a>
    <header class="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line-soft px-4 py-3">
      <ProfileAvatar v-if="me" :name="me.username" :color="me.color" :size="36" />
      <!-- A least width, so the header wraps at a large text size instead of squeezing the name to nothing. -->
      <span class="min-w-[7rem] flex-1 truncate text-[18px] font-semibold" data-test="profile-name">{{ me?.username }}</span>
      <div class="flex items-center gap-1" role="group" :aria-label="t('easy.textSize.label')">
        <button type="button" class="grid size-11 place-items-center rounded-sm border border-line text-[15px] font-semibold disabled:opacity-40" :disabled="!canShrink" :aria-label="t('easy.textSize.smaller')" @click="shrink"><span dir="ltr">A−</span></button>
        <button type="button" class="grid size-11 place-items-center rounded-sm border border-line text-[20px] font-semibold disabled:opacity-40" :disabled="!canGrow" :aria-label="t('easy.textSize.larger')" @click="grow"><span dir="ltr">A+</span></button>
      </div>
      <!-- R3-6-03: a way to the guide for the person who gets stuck here; it
           opens at the simple view's own section (lib/helpTopics.ts). -->
      <button type="button" class="min-h-11 rounded-sm border border-line px-3 py-2 text-[15px] text-text hover:bg-tile" data-test="easy-help" :aria-expanded="help.isOpen.value" aria-controls="help-panel" @click="help.toggle()">
        {{ t('help.toggle') }}
      </button>
      <button type="button" class="min-h-11 rounded-sm px-3 py-2 text-[15px] text-muted hover:bg-tile hover:text-text" @click="normalView">
        {{ t('easy.normalView') }}
      </button>
      <button v-if="me?.profiles" type="button" class="min-h-11 rounded-sm px-3 py-2 text-[15px] text-muted hover:bg-tile hover:text-text" @click="switchProfile()">
        {{ t('userMenu.switchProfile') }}
      </button>
    </header>
    <NowPlayingLine />
    <div class="flex min-h-0 flex-1">
      <main id="easy-main" ref="mainEl" tabindex="-1" class="min-h-0 min-w-0 flex-1 overflow-y-auto focus:outline-hidden">
        <RouterView />
      </main>
      <HelpPanel />
    </div>
    <nav v-if="entries.length > 1" :aria-label="t('easy.navLabel')" class="grid border-t border-line-soft bg-side pb-[env(safe-area-inset-bottom)]" :style="{ gridTemplateColumns: `repeat(${entries.length}, minmax(0, 1fr))` }">
      <RouterLink
        v-for="e in entries"
        :key="e.path"
        :to="e.path"
        class="flex min-h-16 flex-col items-center justify-center gap-1 px-2 py-2 text-[15px]"
        :class="route.path.startsWith(e.path) ? 'font-semibold text-accent' : 'text-muted'"
        :aria-current="route.path.startsWith(e.path) ? 'page' : undefined"
      >
        <Icon :name="e.icon" :size="26" />
        <!-- A long word (Fernbedienung) at a large text size is hyphenated, not cut off at the screen's edge. -->
        <span class="max-w-full text-center leading-tight break-words hyphens-auto">{{ t(e.label) }}</span>
      </RouterLink>
    </nav>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import HelpPanel from '@/components/help/HelpPanel.vue'
import { useHelp } from '@/composables/useHelp'
import NowPlayingLine from '@/components/easy/NowPlayingLine.vue'
import ProfileAvatar from '@/components/profiles/ProfileAvatar.vue'
import { useLibrary } from '@/composables/useLibrary'
import { useAuth } from '@/composables/useAuth'
import { useTextSize } from '@/lib/textSize'

const { t } = useI18n()
const help = useHelp()
const route = useRoute()
const router = useRouter()
const { me, switchProfile, setSimple } = useAuth()
const { zoom, canGrow, canShrink, grow, shrink } = useTextSize()
const mainEl = ref<HTMLElement | null>(null)

// The entries grow with the packages (E3 adds the TV); a single entry would need no bar.
// Films appear only when a library server (Plex, Jellyfin or Emby) is connected.
const lib = useLibrary()
onMounted(() => void lib.load())
const entries = computed(() => [
  { path: '/easy/recordings', icon: 'recordings', label: 'easy.nav.recordings' },
  { path: '/easy/tv', icon: 'guide', label: 'easy.nav.tv' },
  ...(lib.hasServers.value ? [{ path: '/easy/films', icon: 'library', label: 'easy.nav.films' }] : []),
  { path: '/easy/remote', icon: 'control', label: 'easy.nav.remote' },
])

async function normalView() {
  await setSimple(false)
  void router.push('/')
}
</script>
