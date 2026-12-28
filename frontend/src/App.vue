<!--
  Core shell (CONCEPT.md, "Navigation"): a persistent sidebar plus top bar
  around the routed hub views. Loads user preferences and the sidebar
  contents once at startup; both come straight from the backend, so this is
  where "the box is unreachable" first becomes visible.

  Gated by auth (src/composables/useAuth.ts): while whoami hasn't answered
  yet, nothing renders; once it has, either UnreachableScreen (no answer at
  all), LoginScreen (a 401), ProfilePicker (the door is open, but this
  device hasn't picked a profile) or the shell does.
-->
<template>
  <!-- Nothing shows while whoami is pending; on a slow network that would be a
       blank screen, so a line appears if it takes longer than a moment. -->
  <!-- The pairing page of a phone takes a code from the TV: it needs no login, nothing else on the page. -->
  <main v-if="route.name === 'pair'" class="h-screen w-screen overflow-y-auto bg-bg text-text">
    <RouterView />
  </main>
  <div v-else-if="!authState.checked" class="flex h-screen w-screen items-center justify-center bg-bg">
    <p role="status" class="late-hint text-[13.5px] text-muted">{{ t('unreachable.checking') }}</p>
  </div>
  <UnreachableScreen v-else-if="authState.unreachable" :check="check" :detail="authState.unreachableDetail" />
  <LoginScreen v-else-if="!authState.authenticated" />
  <ProfilePicker v-else-if="authState.profileRequired" @chosen="onProfileChosen" />
  <!-- The setup wizard has the whole screen to itself: no menu, no search,
       nothing to wander off to before the box is set up. -->
  <!-- The Help panel docks beside it: the wizard's "Read the manual" buttons open it, and without it they did nothing. -->
  <div v-else-if="route.name === 'onboarding'" class="flex h-screen w-screen overflow-hidden bg-bg text-text">
    <main class="min-w-0 flex-1 overflow-y-auto">
      <RouterView />
    </main>
    <HelpPanel />
  </div>
  <!-- The simple view: a quiet shell of its own, same pages API (docs/SIMPLEVIEW_PLAN.md). -->
  <SimpleShell v-else-if="route.meta.easy" />
  <div v-else class="flex h-screen w-screen overflow-hidden bg-bg text-text">
    <!-- First stop for keyboard users: past sidebar and top bar. -->
    <a
      href="#main"
      class="sr-only focus:not-sr-only focus:fixed focus:inset-s-3 focus:top-3 focus:z-50 focus:rounded-sm focus:bg-accent focus:px-3 focus:py-2 focus:text-[13.5px] focus:font-semibold focus:text-bg"
      @click.prevent="focusMain"
    >
      {{ t('app.skipToContent') }}
    </a>
    <AppSidebar :sections="navigation.navigation?.sections ?? fallbackSections" />
    <div class="flex min-w-0 flex-1 flex-col">
      <AppTopBar />
      <StatusStrip />
      <main id="main" ref="mainEl" tabindex="-1" class="flex-1 overflow-y-auto focus:outline-hidden">
        <PageBoxMark />
        <RouterView />
      </main>
    </div>
    <RemotePanel />
    <HelpPanel />
    <WhatsNewDialog />
    <GuidedTour />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import WhatsNewDialog from '@/components/WhatsNewDialog.vue'
import GuidedTour from '@/components/GuidedTour.vue'
import { RouterView, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppSidebar from './components/AppSidebar.vue'
import AppTopBar from './components/AppTopBar.vue'
import StatusStrip from './components/StatusStrip.vue'
import PageBoxMark from './components/PageBoxMark.vue'
import LoginScreen from './components/LoginScreen.vue'
import ProfilePicker from './components/profiles/ProfilePicker.vue'
import UnreachableScreen from './components/UnreachableScreen.vue'
import RemotePanel from './components/control/RemotePanel.vue'
import HelpPanel from './components/help/HelpPanel.vue'
import SimpleShell from './components/easy/SimpleShell.vue'
import { usePreferencesStore } from './stores/preferences'
import { useNavigationStore } from './stores/navigation'
import { useNotificationsStore } from './stores/notifications'
import { useBoxesStore } from './stores/boxes'
import { useAuth } from './composables/useAuth'
import { useGlobalShortcuts } from './composables/useGlobalShortcuts'
import type { NavSection } from './api/types'

const preferences = usePreferencesStore()
const navigation = useNavigationStore()
const notifications = useNotificationsStore()
const boxes = useBoxesStore()
const { authState, check } = useAuth()
useGlobalShortcuts()
const { t } = useI18n()

// The skip link and page changes put the keyboard (and a screen reader) at
// the start of the page's content, not back at the top of the sidebar —
// without scrolling, so a deep link like /settings#push keeps its place.
const mainEl = ref<HTMLElement | null>(null)
function focusMain() {
  mainEl.value?.focus({ preventScroll: true })
}
const route = useRoute()
const router = useRouter()
// Not on the first page load: the skip link should be the first Tab stop.
let firstPageShown = false
void router.isReady().then(() => {
  firstPageShown = true
})
watch(
  () => route.path,
  async (path, before) => {
    if (!firstPageShown || before === undefined || path === before) return
    await nextTick()
    focusMain()
  },
)

// Signed in while the address still says /login (a password just typed, a
// profile just picked, the box answering again): carry on to where the
// visitor was headed.
watch(
  () => authState.authenticated && !authState.profileRequired && !authState.unreachable,
  (inShell) => {
    if (!inShell || route.name !== 'login') return
    const target = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') ? route.query.redirect : '/'
    void router.replace(target)
  },
  { flush: 'post' },
)

// Shown only while the backend has never answered yet, so the sidebar
// isn't just empty — Dashboard and Settings always exist.
const fallbackSections: NavSection[] = [
  { id: 'main', items: [{ id: 'dashboard', kind: 'core', label: 'nav.dashboard', icon: 'dashboard', path: '/' }] },
  { id: 'bottom', items: [{ id: 'settings', kind: 'core', label: 'nav.settings', icon: 'settings', path: '/settings' }] },
]

function loadShellData() {
  void preferences.load()
  void navigation.load()
  void notifications.load()
  notifications.connect()
  void boxes.load()
  // Which box answers changes without anyone asking.
  if (!boxTimer) boxTimer = setInterval(() => void boxes.refresh(), 30_000)
}
let boxTimer: ReturnType<typeof setInterval> | undefined

// Leaving the signed-in shell (login form, error screen, unmount): no
// background read of the box list may go on behind it.
function stopShellWork() {
  if (boxTimer) clearInterval(boxTimer)
  boxTimer = undefined
  boxes.stopWatching()
}
onBeforeUnmount(stopShellWork)

// The shell owns its data: it starts when the visitor is signed in with a
// profile and the box answers, and stops when any of that stops being true
// (login form, profile picker, connectivity screen). Nothing depends on an
// event from a child screen, which may already be gone when it would fire
// (report B01).
const inShell = computed(() => authState.authenticated && !authState.profileRequired && !authState.unreachable)
watch(
  inShell,
  (now) => {
    if (now) {
      loadShellData()
    } else {
      notifications.disconnect()
      stopShellWork()
    }
  },
  { immediate: true },
)

onMounted(async () => {
  // The router's first guard usually checked already; a pending check is shared.
  if (!authState.checked) await check()
})

// A fresh start under the new profile: no view or store keeps the
// previous profile's data.
function onProfileChosen() {
  window.location.reload()
}

</script>
