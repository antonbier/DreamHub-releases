// Routes mirror the hub paths declared in backend/internal/hub/v1.go
// (Descriptor.Path) and the core routes in Navigation() (dashboard,
// settings). Every v1 hub now has a real screen. Diagnostics used to be its
// own core route; it's now a tab inside DeviceHubView.vue, so /diagnostics
// redirects there instead of 404ing an old bookmark or link. SystemHub and
// AdminHub merged into DeviceHub (docs/archive/ADMINHUB_PLAN.md, #47); /system and
// /admin redirect to /device (with the matching tab) for the same reason.
import type { Permission } from '@/api/types'
import { useAuth } from '@/composables/useAuth'
import { createRouter, createWebHistory } from 'vue-router'
import { isSetupDone } from '@/lib/onboarding'
import { routerBase } from '@/lib/box'
import { iptvQuery, isOldIptvLink } from '@/lib/iptvLinks'

const router = createRouter({
  // /b/<id> when the page is about another box than the first (lib/box.ts).
  history: createWebHistory(routerBase),
  routes: [
    {
      path: '/',
      name: 'dashboard',
      component: () => import('@/views/DashboardView.vue'),
    },
    {
      // /settings/<group>, the group ids of src/lib/settingsTabs.ts (the old tab ids are redirected by SettingsView); plain
      // /settings opens the first one.
      path: '/settings/:tab?',
      name: 'settings',
      component: () => import('@/views/SettingsView.vue'),
    },
    {
      // Nothing to render: App.vue shows the password screen or the
      // profile picker instead of the shell while nobody is signed in, and
      // this path is where the address bar says so.
      path: '/login',
      name: 'login',
      component: { render: () => null },
    },
    {
      // The simple view (docs/SIMPLEVIEW_PLAN.md): its own shell (App.vue
      // picks it by meta.easy) and a few large pages.
      path: '/easy/recordings',
      name: 'easy-recordings',
      component: () => import('@/views/EasyRecordingsView.vue'),
      meta: { easy: true },
    },
    {
      path: '/easy/tv',
      name: 'easy-tv',
      component: () => import('@/views/EasyTvView.vue'),
      meta: { easy: true },
    },
    {
      path: '/easy/films',
      name: 'easy-films',
      component: () => import('@/views/EasyFilmsView.vue'),
      meta: { easy: true },
    },
    {
      path: '/easy/remote',
      name: 'easy-remote',
      component: () => import('@/views/EasyRemoteView.vue'),
      meta: { easy: true },
    },
    {
      // A phone pairs with the TV (M2): public, the one-time code in the address fragment is the credential, so it
      // opens before any login (App.vue, and the guard below).
      path: '/pair',
      name: 'pair',
      component: () => import('@/views/PairView.vue'),
    },
    {
      path: '/onboarding',
      name: 'onboarding',
      component: () => import('@/views/OnboardingView.vue'),
      meta: { perm: 'settings.global' },
    },
    {
      // MediaHub, GuideHub and SeriesHub have their own real screens
      // (ROADMAP.md, "v1 — hubs"); the rest still render the shared
      // placeholder below.
      path: '/media',
      name: 'media',
      component: () => import('@/views/MediaHubView.vue'),
    },
    {
      path: '/guide',
      name: 'guide',
      component: () => import('@/views/GuideHubView.vue'),
    },
    {
      // The library hub (docs/PLAN_LIBRARY.md): every media server in one
      // place. Always in the menu; it explains itself while none is connected.
      path: '/library',
      name: 'library',
      component: () => import('@/views/LibraryView.vue'),
    },
    {
      // One film of one server (L2d): the details, Available on, play, mark watched.
      path: '/library/film/:instance/:ref',
      name: 'libraryFilm',
      component: () => import('@/views/LibraryFilmView.vue'),
    },
    {
      // One series of one server (L2e): seasons, episodes, play, mark by preview.
      path: '/library/series/:instance/:ref',
      name: 'librarySeries',
      component: () => import('@/views/LibrarySeriesView.vue'),
    },
    {
      // One recognised title of the box's own recordings (U1): its recordings, by season for a series.
      path: '/library/box/:ref',
      name: 'libraryBox',
      component: () => import('@/views/LibraryBoxView.vue'),
    },
    {
      // The recordings of the box that are in no library entry, and why (U2).
      path: '/library/unmatched',
      name: 'libraryUnmatched',
      component: () => import('@/views/LibraryUnmatchedView.vue'),
    },
    // The old addresses (bookmarks, tiles, search results) lead into the library.
    { path: '/plex', redirect: '/library' },
    { path: '/jellyfin', redirect: '/library' },
    {
      // StreamHub: live TV in the browser; ?ref= starts a channel,
      // ?recording=<path>&title= plays a recording.
      path: '/stream',
      name: 'stream',
      component: () => import('@/views/StreamHubView.vue'),
    },
    {
      // All results of a search (SEARCH_PLAN.md, step 2): ?q= is the query.
      path: '/search',
      name: 'search',
      component: () => import('@/views/SearchView.vue'),
    },
    {
      path: '/radio',
      name: 'radio',
      component: () => import('@/views/RadioHubView.vue'),
    },
    // The Series menu item is gone (docs/PLAN_LIBRARY_UX3.md, V3): the marker
    // list lives in the TimerHub, the old addresses still arrive there.
    { path: '/series', redirect: '/timers' },
    { path: '/series/:id(\\d+)', redirect: (to) => `/timers/series/${to.params.id}` },
    {
      path: '/timers/series/:id(\\d+)',
      name: 'series-detail',
      component: () => import('@/views/SeriesDetailView.vue'),
      props: (route) => ({ id: Number(route.params.id) }),
    },
    {
      path: '/discovery',
      name: 'discovery',
      component: () => import('@/views/DiscoveryHubView.vue'),
    },
    {
      path: '/timers',
      name: 'timers',
      component: () => import('@/views/TimerHubView.vue'),
    },
    {
      path: '/diagnostics',
      redirect: { path: '/device', query: { tab: 'diagnostics' } },
    },
    {
      path: '/system',
      redirect: (to) => ({ path: '/device', query: to.query }),
    },
    {
      path: '/admin',
      redirect: { path: '/device', query: { tab: 'admin' } },
    },
    {
      path: '/device',
      name: 'device',
      component: () => import('@/views/DeviceHubView.vue'),
      meta: { perm: 'system' },
    },
    {
      // IPTV (docs/IPTV_REWORK.md): one page, no tabs. The tabs' old
      // addresses (?tab=…), /netcast and the channel list's old IPTV and
      // Netcast tabs lead here; iptvQuery says what they become.
      path: '/iptv',
      name: 'iptv',
      beforeEnter: (to) => {
        if (isOldIptvLink(to.query)) return { path: '/iptv', query: iptvQuery(to.query), replace: true }
      },
      component: () => import('@/views/IptvHubView.vue'),
    },
    {
      path: '/netcast',
      redirect: (to) => ({ path: '/iptv', query: iptvQuery(to.query) }),
    },
    {
      path: '/channels',
      name: 'channels',
      beforeEnter: (to) => {
        const tab = to.query.tab
        if (tab === 'iptv') return { path: '/iptv', query: {} }
        if (tab === 'netcast') return { path: '/iptv', query: iptvQuery({ tab: 'netcast' }) }
      },
      component: () => import('@/views/ChannelHubView.vue'),
      meta: { perm: 'channels.manage' },
    },
    {
      path: '/control',
      name: 'control',
      component: () => import('@/views/ControlHubView.vue'),
    },
    {
      // AppsHub renamed+widened Extension Hub (docs/APPSHUB_PLAN.md,
      // App1) — an old /extensions bookmark/link still lands on the
      // same content, now the hub's default tab.
      path: '/extensions',
      redirect: { path: '/apps' },
    },
    {
      path: '/apps',
      name: 'apps',
      component: () => import('@/views/AppsHubView.vue'),
    },
    {
      // AutomationHub (docs/assistant/RULES_PLAN.md, R5): admin only.
      path: '/automation',
      name: 'automation',
      component: () => import('@/views/AutomationHubView.vue'),
      meta: { perm: 'automation.manage' },
    },
    {
      path: '/:pathMatch(.*)*',
      name: 'not-found',
      component: () => import('@/views/NotFoundView.vue'),
    },
  ],
})

// Signed-out visitors (password screen, profile picker) live at /login and
// come back to where they were headed. The setup wizard is offered to an
// admin only while the box has no configuration yet (lib/onboarding.ts);
// re-running it later is a deliberate navigation from Settings.
// A profile is known before the first page is chosen, so the guards below
// can ask what it may do (the server refuses anyway — this only keeps a
// viewer from landing on a page that can't show them anything).
router.beforeEach(async (to) => {
  if (to.name === 'pair') return
  const { authState, me, can, check, simple } = useAuth()
  if (!authState.checked) await check()
  if (me.value === null) {
    if (to.name === 'login') return
    return { name: 'login', query: to.fullPath === '/' ? {} : { redirect: to.fullPath } }
  }
  if (to.name === 'login') {
    const target = typeof to.query.redirect === 'string' && to.query.redirect.startsWith('/') ? to.query.redirect : '/'
    return target === '/login' ? { path: '/' } : { path: target }
  }
  // A profile in the simple view stays in it: any page outside it leads to its start page.
  if (simple.value && !to.meta.easy && to.name !== 'login') return { path: '/easy/recordings' }
  const need = to.meta.perm as Permission | undefined
  // Not silent: the start page says the link was not open to this profile (F-070).
  if (need && !can(need)) return { path: '/', query: { restricted: '1' } }
  // The wizard sets up the box for the household: only for those who may.
  if (!can('settings.global')) {
    if (to.name === 'onboarding') return { path: '/' }
    return
  }
  if (to.name !== 'onboarding' && to.name !== 'not-found' && !(await isSetupDone())) {
    return { name: 'onboarding' }
  }
})

export default router
