<!--
  The central settings menu (CONCEPT.md, "Settings"): rendered from
  GET /api/v1/settings — every section and field the backend registers shows
  up here with no frontend-side list to keep in sync; only where a section
  sits (src/lib/settingsTabs.ts) and the panels that are not schema fields
  (API tokens, push test, install, backup, profiles, boxes, servers) are
  placed by hand.

  Six groups in a list on the left (on a phone: the list first, then the
  group), each a stack of folding cards with a one-line summary and a state;
  the rarely needed ones come last. A search on top finds a
  group, a card or a single field. Drafts survive switching groups (one form
  for the whole page); a bar that sticks to the bottom says how many cards have
  unsaved changes and saves them all. Every group has its own address
  (/settings/media); the old tab addresses (/settings/library, /settings/ai …)
  and /settings/library#tmdb or /settings#tmdb land on the right group and open
  the card.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="mb-4 flex flex-wrap items-center gap-x-5 gap-y-3">
      <h1 class="text-[26px] font-bold">{{ t('settings.page.title') }}</h1>
      <input
        v-model="query"
        type="search"
        class="min-w-[220px] max-w-[520px] flex-1 rounded-sm border border-line bg-field px-3 py-2 text-[14px] text-text placeholder:text-faint"
        :placeholder="t('settings.page.searchPlaceholder')"
        :aria-label="t('settings.page.search')"
        data-test="settings-search"
      />
    </div>

    <p v-if="form.loading.value" class="text-[14px] text-muted">{{ t('common.loading') }}</p>
    <div v-else-if="form.loadFailed.value" class="rounded-sm border border-line bg-tile p-5">
      <p class="mb-3 text-[14px] text-muted">{{ t('settings.page.loadFailed') }}</p>
      <button type="button" class="text-[13.5px] text-accent hover:underline" @click="form.load()">
        {{ t('common.retry') }}
      </button>
    </div>
    <template v-else>
      <!-- Search results replace the page while something is typed. -->
      <div v-if="query.trim()" data-test="settings-results">
        <p v-if="hits.length === 0" class="text-[14px] text-muted">{{ t('settings.page.noHits', { query: query.trim() }) }}</p>
        <template v-else>
          <p class="mb-3 text-[13.5px] text-muted">{{ t('settings.page.hits', { n: hits.length }, hits.length) }}</p>
          <RouterLink v-for="h in hits" :key="h.key" :to="h.to" class="mb-2 flex flex-wrap items-baseline gap-x-3 rounded-sm border border-line bg-tile px-3.5 py-2.5 hover:bg-hover" @click="query = ''">
            <span class="text-[14.5px] font-semibold">{{ h.label }}</span>
            <span class="text-[12.5px] text-faint">{{ h.path }}</span>
          </RouterLink>
        </template>
      </div>

      <div v-else class="grid grid-cols-[250px_1fr] items-start gap-5 below-md:grid-cols-1">
        <nav v-if="showList" :aria-label="t('settings.page.groups')" class="flex flex-col gap-0.5 below-md:gap-1.5">
          <RouterLink
            v-for="g in groups"
            :key="g.id"
            :to="`/settings/${g.id}`"
            class="flex items-center justify-between gap-2 rounded-sm px-3 py-2 hover:bg-tile"
            :class="!narrow && g.id === activeGroup ? 'bg-tile2 text-text' : 'text-muted'"
            :aria-current="!narrow && g.id === activeGroup ? 'page' : undefined"
            :data-test="`group-${g.id}`"
          >
            <span class="min-w-0">
              <span class="block text-[14.5px]" :class="!narrow && g.id === activeGroup ? 'font-semibold' : ''">{{ g.title }}</span>
              <span class="block truncate text-[12.5px] font-normal text-faint">{{ g.sub }}</span>
            </span>
            <span v-if="g.dirty" class="h-1.5 w-1.5 shrink-0 rounded-full bg-accent" :title="t('settings.page.unsavedChanges')" />
            <span v-if="g.dirty" class="sr-only">{{ t('settings.page.unsavedChanges') }}</span>
          </RouterLink>
        </nav>

        <div v-if="showContent" class="flex min-w-0 flex-col gap-3">
          <RouterLink v-if="narrow" to="/settings" class="text-[13.5px] text-accent hover:underline">‹ {{ t('settings.page.title') }}</RouterLink>
          <h2 v-if="narrow" class="text-[19px] font-bold">{{ t(`settings.group.${activeGroup}.title`) }}</h2>
          <p class="text-[13.5px] text-muted">{{ t(`settings.group.${activeGroup}.intro`) }}</p>

          <!-- A request from another box to take over this one's settings: shown wherever you are in System. -->
          <TakeoverIncoming v-if="activeGroup === 'system' && can('system')" />

          <template v-for="card in cards" :key="card.id">
            <!-- Schema sections -->
            <SettingsFold
              v-if="card.id === 'tv' || card.id === 'ai'"
              :id="card.id"
              :title="card.title"
              :summary="card.summary"
             
              :open="isOpen(card)"
              :dirty="cardDirty(card)"
              @toggle="setOpen(card.id, $event)"
            >
              <AiSettingsPanel v-if="card.id === 'ai'" :section="card.sections![0]" :form="form" />
              <TvPanel v-else :section="card.sections![0]" :form="form" />
            </SettingsFold>
            <SettingsSectionCard
              v-else-if="card.sections && card.id !== 'media'"
              :sections="card.sections"
              :form="form"
              :title="card.title"
              :summary="card.summary"
              :connector-of="connectorState"
              :intro="card.intro"
             
              :advanced-keys="ADVANCED_KEYS"
              :open="isOpen(card)"
              @toggle="setOpen(card.id, $event)"
            >
              <template #extra="{ dirty }">
                <template v-if="card.id === 'jellyseerr'"><SeerrConnectionTest :section="card.sections[0]" :form="form" :dirty="dirty" @tested="loadConnectors" /></template>
                <template v-else-if="card.id === 'immich'"><ImmichAlbumsPanel :form="form" /></template>
                <template v-else-if="card.id === 'push'"><PushPanel class="mt-4" /></template>
                <template v-else-if="card.id === 'library'">
                  <!-- SerienRecorder has no settings (it is detected): a read-only line. -->
                  <p id="seriesSource" class="mt-4 scroll-mt-20 text-[13.5px] text-muted">
                    <span class="font-semibold text-text">{{ t('settings.library.seriesSource') }}:</span>
                    {{ seriesRecorderOk ? t('settings.library.seriesSourceOn') : t('settings.library.seriesSourceOff') }}
                  </p>
                  <LibraryServersPanel v-if="can('settings.global')" class="mt-4" />
                </template>
              </template>
            </SettingsSectionCard>

            <!-- Panels that are not schema fields -->
            <SettingsFold v-else :id="card.id" :title="card.title" :summary="card.summary" :status="card.status" :tone="card.tone" :open="isOpen(card)" :dirty="cardDirty(card)" @toggle="setOpen(card.id, $event)">
              <NamingSchemePanel v-if="card.id === 'media'" :section="card.sections![0]" :form="form" />
              <template v-else-if="card.id === 'profiles'">
                <MyPinPanel />
                <ProfilesPanel v-if="can('profiles')" class="mt-4" />
              </template>
              <ApiTokensPanel v-else-if="card.id === 'tokens'" />
              <SecureConnectionPanel v-else-if="card.id === 'secure'" />
              <InstallPanel v-else-if="card.id === 'install'" />
              <BoxesPanel v-else-if="card.id === 'boxes'" />
              <BackupPanel v-else-if="card.id === 'backup'" @restored="form.load()" />
              <AboutPanel v-else-if="card.id === 'about'" />
              <template v-else-if="card.id === 'diagnostics'">
                <p class="text-[13px] text-muted">{{ t('settings.system.diagnostics.body') }}</p>
                <RouterLink to="/device?tab=diagnostics" class="mt-3 inline-block text-[13.5px] text-accent hover:underline">{{ t('settings.system.diagnostics.open') }}</RouterLink>
              </template>
              <template v-else-if="card.id === 'wizard'">
                <p class="text-[13px] text-muted">{{ t('settings.system.wizard.body') }}</p>
                <RouterLink to="/onboarding" class="mt-3 inline-block text-[13.5px] text-accent hover:underline">{{ t('settings.page.runWizard') }}</RouterLink>
              </template>
            </SettingsFold>
          </template>

          <p v-if="activeGroup === 'boxes' && can('settings.global')" class="px-1 text-[13.5px] text-muted">
            {{ t('settings.page.boxSettingsHint') }}
            <RouterLink to="/device" class="text-accent hover:underline">{{ t('settings.page.boxSettingsLink') }}</RouterLink>
          </p>
        </div>
      </div>
    </template>

    <!-- Sticks to the bottom while anything is unsaved: nobody has to scroll to find Save. -->
    <div v-if="anyDirty" class="sticky bottom-0 z-30 -mx-6 mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-accent bg-tile px-6 py-3 below-md:-mx-4 below-md:px-4" role="region" :aria-label="t('settings.page.unsavedChanges')" data-test="save-bar">
      <p class="min-w-[180px] flex-1 text-[13.5px]">
        <span class="font-semibold">{{ t('settings.page.dirtyCount', { n: dirtyCards.length }, dirtyCards.length) }}</span>
        <span class="text-muted"> · {{ dirtyCards.join(', ') }}</span>
        <span v-if="saveFailed" class="block text-warn" role="alert" data-test="save-failed">{{ savedNames.length ? t('settings.page.savePartial', { saved: savedNames.join(', '), failed: failedNames.join(', ') }) : t('settings.page.saveFailed') }}</span>
      </p>
      <button type="button" class="text-[13.5px] text-muted hover:text-text" :disabled="saving" data-test="discard-all" @click="discardAll">{{ t('settings.page.discardAll') }}</button>
      <button type="button" class="btn-primary" :disabled="saving" data-test="save-all" @click="saveAll">{{ saving ? t('settings.page.saving') : saveFailed ? t('settings.page.retryFailed') : t('settings.page.saveAll') }}</button>
    </div>

    <div v-if="leaveAsk" class="fixed inset-0 z-40 flex items-center justify-center bg-black/50 p-4" @click.self="answerLeave(true)">
      <div ref="leavePanel" role="alertdialog" aria-modal="true" tabindex="-1" aria-labelledby="leave-title" aria-describedby="leave-body" class="w-full max-w-[420px] rounded-lg border border-line bg-tile p-5 shadow-lg" data-test="leave-dialog">
        <h2 id="leave-title" class="text-[17px] font-bold">{{ t('settings.page.leaveTitle') }}</h2>
        <p id="leave-body" class="mt-1 text-[13.5px] text-muted">{{ t('settings.page.leaveBody') }}</p>
        <div class="mt-5 flex flex-wrap items-center gap-4">
          <button type="button" class="btn-primary" data-test="leave-stay" @click="answerLeave(true)">{{ t('settings.page.leaveStay') }}</button>
          <button type="button" class="text-[13.5px] text-muted hover:text-text" data-test="leave-go" @click="answerLeave(false)">{{ t('settings.page.leaveGo') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AiSettingsPanel from '@/components/settings/AiSettingsPanel.vue'
import SettingsFold from '@/components/settings/SettingsFold.vue'
import SettingsSectionCard from '@/components/settings/SettingsSectionCard.vue'
import ApiTokensPanel from '@/components/settings/ApiTokensPanel.vue'
import TvPanel from '@/components/settings/TvPanel.vue'
import ImmichAlbumsPanel from '@/components/settings/ImmichAlbumsPanel.vue'
import NamingSchemePanel from '@/components/settings/NamingSchemePanel.vue'
import PushPanel from '@/components/settings/PushPanel.vue'
import SecureConnectionPanel from '@/components/settings/SecureConnectionPanel.vue'
import InstallPanel from '@/components/settings/InstallPanel.vue'
import BackupPanel from '@/components/settings/BackupPanel.vue'
import TakeoverIncoming from '@/components/settings/TakeoverIncoming.vue'
import AboutPanel from '@/components/settings/AboutPanel.vue'
import LibraryServersPanel from '@/components/settings/LibraryServersPanel.vue'
import MyPinPanel from '@/components/profiles/MyPinPanel.vue'
import ProfilesPanel from '@/components/profiles/ProfilesPanel.vue'
import BoxesPanel from '@/components/settings/BoxesPanel.vue'
import { useAuth } from '@/composables/useAuth'
import { useFocusTrap } from '@/composables/useFocusTrap'
import { useBoxesStore } from '@/stores/boxes'
import { useNavigationStore } from '@/stores/navigation'
import { usePreferencesStore } from '@/stores/preferences'
import { isSupportedLocale } from '@/i18n'
import { api } from '@/api/client'
import { useSettingsForm } from '@/composables/useSettingsForm'
import { useSettingsText } from '@/composables/useSettingsText'
import { groupOfSection, isSettingsTab, legacyGroup, SETTINGS_TABS, settingsTabFor, type SettingsTab } from '@/lib/settingsTabs'
import type { ConnectorState, SettingSection } from '@/api/types'
import SeerrConnectionTest from '@/components/settings/SeerrConnectionTest.vue'

const { t } = useI18n()
const { sectionTitle, fieldLabel } = useSettingsText()
const form = useSettingsForm()
const route = useRoute()
const router = useRouter()
const preferences = usePreferencesStore()
const navigation = useNavigationStore()
const boxStore = useBoxesStore()
const { can } = useAuth()

// ---- cards: what each group holds -------------------------------------------

interface Card {
  id: string // the element id, and the key of the open/closed state
  title: string
  summary?: string // panels only; a schema card works its own out
  status?: string
  tone?: 'ok' | 'warn' | 'plain'
  rare?: boolean
  // A paragraph above the card's fields.
  intro?: string
  // Open until a person closes it: the one card of a group most people come for.
  open?: boolean
  sections?: SettingSection[]
}

// Fields folded under "Advanced" in their card: set once, rarely touched.
const ADVANCED_KEYS: ReadonlySet<string> = new Set(['push.token'])
// Old section ids that now sit inside another card (links to them open that card).
const CARD_ALIASES: Record<string, string> = { plex: 'library', jellyfin: 'library', servers: 'library', seriesSource: 'library', tvmaze: 'tmdb', omdb: 'tmdb', fanart: 'tmdb', automation: 'mcp' }

const panelCard = (id: string, titleKey: string, extra: Partial<Card> = {}): Card => ({ id, title: t(titleKey), summary: t(`settings.page.panel.${id}`), ...extra })

// Sections of one group in schema order, minus those that are only a panel's fields.
function sectionsOf(group: SettingsTab): SettingSection[] {
  return form.sections.value.filter((s) => groupOfSection(s) === group && (s.id === 'tv' || s.fields.some((f) => !f.hidden)))
}

// The cards of a group, most-used first and the seldom ones last.
function buildCards(group: SettingsTab): Card[] {
  const secs = sectionsOf(group)
  const by = (id: string) => secs.find((s) => s.id === id)
  const sectionCard = (id: string, extra: Partial<Card> = {}): Card[] => {
    const s = by(id)
    return s ? [{ id, title: sectionTitle(s), sections: [s], ...extra }] : []
  }
  const merged = (ids: string[], titleKey: string, extra: Partial<Card> = {}): Card[] => {
    const list = ids.map(by).filter((s): s is SettingSection => Boolean(s))
    return list.length ? [{ id: list[0].id, title: t(titleKey), sections: list, ...extra }] : []
  }
  switch (group) {
    case 'general':
      return [...sectionCard('general', { open: true }), ...sectionCard('hubs', { title: t('settings.page.cards.features'), intro: t('settings.tabIntro.hubs') }), panelCard('install', 'settings.install.title', { rare: true })]
    case 'media':
      return [
        ...sectionCard('media', { title: t('settings.page.cards.naming'), summary: t('settings.page.panel.naming') }),
        ...sectionCard('library', { title: t('settings.libraryServers.title') }),
        ...merged(['tmdb', 'tvmaze', 'omdb', 'fanart'], 'settings.page.cards.info'),
        ...sectionCard('jellyseerr'),
      ]
    case 'services':
      return [
        ...sectionCard('push', { open: true, intro: t('settings.tabIntro.notifications') }),
        ...sectionCard('ai', { title: t('settings.page.cards.ai'), summary: t('settings.page.panel.ai') }),
        ...merged(['mcp', 'automation'], 'settings.page.cards.assistants', { intro: t('settings.page.assistantsIntro') }),
      ]
    case 'tv':
      return [
        ...sectionCard('tv', { title: t('settings.page.cards.tv'), summary: t('settings.page.panel.tv'), open: true }),
        ...sectionCard('immich'),
      ]
    case 'access':
      return [
        panelCard('profiles', 'settings.page.cards.profiles', { open: true }),
        ...sectionCard('auth'),
        ...(can('system') ? [panelCard('tokens', 'settings.tokens.title', { rare: true })] : []),
        ...sectionCard('network', { rare: true }),
        panelCard('secure', 'settings.secure.title', { rare: true }),
      ]
    case 'boxes': {
      if (!can('settings.global')) return []
      const n = boxStore.boxes.length
      return [
        panelCard('boxes', 'boxes.manage.title', { open: true, ...(n ? { status: t('settings.page.boxCount', { n }, n), tone: 'ok' as const } : {}) }),
        ...sectionCard('webcontrol', { title: t('settings.page.cards.boxLogin') }),
      ]
    }
    case 'system':
      return can('system')
        ? [panelCard('backup', 'system.backup.title', { open: true }), panelCard('diagnostics', 'settings.system.diagnostics.title'), panelCard('about', 'system.about.title'), panelCard('wizard', 'settings.system.wizard.title', { rare: true })]
        : []
  }
}

const cardsByGroup = computed(() => Object.fromEntries(SETTINGS_TABS.map((g) => [g, buildCards(g)])) as Record<SettingsTab, Card[]>)

// A viewer sees only the groups with something of theirs: their personal
// settings and their PIN (the server sends them only their own fields).
const visibleGroups = computed(() => SETTINGS_TABS.filter((g) => g === 'access' || cardsByGroup.value[g].length > 0))
const groups = computed(() =>
  visibleGroups.value.map((id) => ({
    id,
    title: t(`settings.group.${id}.title`),
    sub: t(`settings.group.${id}.sub`),
    dirty: cardsByGroup.value[id].some(cardDirty),
  })),
)

// ---- which group, list or content (a phone shows one at a time) ------------

const narrowQuery = typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia('(max-width: 900px)') : null
const narrow = ref(narrowQuery?.matches ?? false)
const onNarrow = (e: MediaQueryListEvent) => (narrow.value = e.matches)

const wantedTab = computed(() => (typeof route.params.tab === 'string' ? route.params.tab : undefined))
const activeGroup = computed<SettingsTab>(() => settingsTabFor(wantedTab.value, visibleGroups.value) ?? 'general')
// On a phone the bare /settings is the list of groups; on a wide screen it is the first group.
const showList = computed(() => !narrow.value || wantedTab.value === undefined)
const showContent = computed(() => !narrow.value || wantedTab.value !== undefined)
const cards = computed(() => cardsByGroup.value[activeGroup.value])

// ---- open / closed ---------------------------------------------------------

// What a person opened or closed stays; otherwise only the cards marked `open`
// are (a big panel stays closed until asked for), and a card with unsaved
// changes always is.
const openState = reactive<Record<string, boolean | undefined>>({})
function isOpen(card: Card): boolean {
  return cardDirty(card) || (openState[card.id] ?? card.open ?? false)
}
function setOpen(id: string, open: boolean) {
  openState[id] = open
}

// ---- unsaved changes -------------------------------------------------------

function cardDirty(card: Card): boolean {
  return Boolean(card.sections?.some((s) => form.sectionDirty(s)))
}
const dirtySections = computed(() => form.sections.value.filter((s) => form.sectionDirty(s)))
const anyDirty = computed(() => dirtySections.value.length > 0)
const allCards = computed(() => SETTINGS_TABS.flatMap((g) => cardsByGroup.value[g]))
const dirtyCards = computed(() => allCards.value.filter(cardDirty).map((c) => c.title))
const saving = ref(false)
const saveFailed = ref(false)
// After a Save all in which some sections were refused: the names of the cards
// that were saved and of those that were not, so nobody has to work out from
// what disappeared from the bar which one took effect.
const savedNames = ref<string[]>([])
const failedNames = ref<string[]>([])
const cardTitleOf = (section: SettingSection) => allCards.value.find((c) => c.sections?.some((s) => s.id === section.id))?.title ?? section.id

// The general section overlaps with what the top-bar/user-menu already
// manage live (preferences.ts): saving language/appearance here
// must update that reactive state too, or the UI would only pick up the
// change after a reload despite the backend already having it.
function syncPreferences(saved: SettingSection) {
  if (saved.id !== 'general') return
  const value = (key: string) => saved.fields.find((f) => f.key === key)?.value
  const lang = value('general.language')
  if (typeof lang === 'string' && isSupportedLocale(lang)) preferences.setLanguage(lang, { persist: false })
  const appearance = value('general.appearance')
  if (appearance === 'dark' || appearance === 'light' || appearance === 'system') preferences.setAppearance(appearance, { persist: false })
  const timezoneMode = value('general.timezoneMode')
  if (timezoneMode === 'box' || timezoneMode === 'browser' || timezoneMode === 'fixed') preferences.timezoneMode = timezoneMode
  const timezone = value('general.timezone')
  if (typeof timezone === 'string') preferences.timezone = timezone
}

// One save per section (the server checks each as a whole); a section that is
// refused stays marked with its errors and its card opens.
async function saveAll() {
  saving.value = true
  saveFailed.value = false
  const failed: SettingSection[] = []
  const done: SettingSection[] = []
  for (const section of [...dirtySections.value]) {
    try {
      const saved = await form.saveSection(section)
      if (saved) syncPreferences(saved)
      done.push(section)
    } catch {
      failed.push(section)
    }
  }
  const unique = (list: SettingSection[]) => [...new Set(list.map(cardTitleOf))]
  savedNames.value = unique(done)
  failedNames.value = unique(failed)
  saving.value = false
  // Any section can affect the sidebar: a hub's own enable switch, or a
  // connector's settings a hub requires to be available.
  void navigation.load()
  void loadConnectors()
  if (failed.length) {
    saveFailed.value = true
    const card = allCards.value.find((c) => c.sections?.some((s) => s.id === failed[0].id))
    if (card) await showCard(card.id)
  }
}
function discardAll() {
  for (const s of dirtySections.value) form.cancelSection(s)
  saveFailed.value = false
}

// ---- connector states ------------------------------------------------------

const connectors = ref<ConnectorState[]>([])
function connectorState(sectionId: string): ConnectorState['state'] | undefined {
  if (!['general', 'media', 'boxes'].includes(activeGroup.value) || sectionId === 'library') return undefined
  return connectors.value.find((c) => c.id === sectionId)?.state
}
const seriesRecorderOk = computed(() => connectors.value.find((c) => c.id === 'serienrecorder')?.state === 'ok')
async function loadConnectors() {
  if (!can('settings.global')) return
  try {
    connectors.value = (await api.connectors()).connectors
  } catch {
    connectors.value = []
  }
}

// ---- search ----------------------------------------------------------------

const query = ref('')
const fold = (s: string) => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '')
const hits = computed(() => {
  const q = fold(query.value.trim())
  if (!q) return []
  const out: { key: string; label: string; path: string; to: string }[] = []
  for (const g of visibleGroups.value) {
    const groupTitle = t(`settings.group.${g}.title`)
    if (fold(groupTitle).includes(q) || fold(t(`settings.group.${g}.sub`)).includes(q)) out.push({ key: `g:${g}`, label: groupTitle, path: t('settings.page.groupHit'), to: `/settings/${g}` })
    for (const card of cardsByGroup.value[g]) {
      const path = `${groupTitle} › ${card.title}`
      if (fold(card.title).includes(q) || (card.summary && fold(card.summary).includes(q))) out.push({ key: `c:${card.id}`, label: card.title, path: groupTitle, to: `/settings/${g}#${card.id}` })
      // The simple view is chosen in a profile's own form, which has no schema field of its
      // own: the hit leads to the profiles card and says where the choice is (W24). Nothing
      // is switched by following it.
      if (card.id === 'profiles' && can('profiles') && [t('easy.profile.label'), t('easy.profile.hint')].some((x) => fold(x).includes(q))) {
        out.push({ key: 'x:simpleView', label: t('easy.profile.label'), path: `${path} › ${t('settings.page.simpleViewWhere')}`, to: `/settings/${g}#${card.id}` })
      }
      for (const sec of card.sections ?? []) {
        // A card of several sections names the section too ("… › Title info › OMDb"): "API key" alone does not say whose.
        const where = card.sections!.length > 1 ? `${path} › ${sectionTitle(sec)}` : path
        for (const f of sec.fields) {
          if (f.hidden) continue
          const label = fieldLabel(f)
          if (fold(label).includes(q) || (card.sections!.length > 1 && fold(`${sectionTitle(sec)} ${label}`).includes(q))) out.push({ key: `f:${f.key}`, label: card.sections!.length > 1 ? `${sectionTitle(sec)} · ${label}` : label, path: where, to: `/settings/${g}#setting-${f.key}` })
        }
      }
    }
  }
  return out
})

// ---- addresses: old tabs, old #sections, jumping to a card or field --------

// Where a #hash points: the group and the card (a section merged into a card,
// a field of a section, an old section id).
function locate(hash: string): { group: SettingsTab; card: Card } | undefined {
  const id = hash.replace(/^#/, '')
  if (!id) return undefined
  const sectionKey = id.startsWith('setting-') ? form.sections.value.find((s) => s.fields.some((f) => `setting-${f.key}` === id))?.id : undefined
  const wanted = sectionKey ?? CARD_ALIASES[id] ?? id
  for (const g of SETTINGS_TABS) {
    const card = cardsByGroup.value[g].find((c) => c.id === wanted || c.sections?.some((s) => s.id === wanted))
    if (card) return { group: g, card }
  }
  return undefined
}

async function showCard(cardId: string) {
  openState[cardId] = true
  await nextTick()
  document.getElementById(cardId)?.scrollIntoView({ block: 'start' })
}

async function scrollToHash() {
  const id = route.hash.slice(1)
  if (!id) return
  const found = locate(route.hash)
  if (found) openState[found.card.id] = true
  await nextTick()
  const el = document.getElementById(id) ?? (found ? document.getElementById(found.card.id) : null)
  el?.scrollIntoView({ block: id.startsWith('setting-') ? 'center' : 'start' })
  // A link to one field (the search: "Settings › Library › Jellyseerr") lands in it.
  if (id.startsWith('setting-') && el && 'focus' in el) (el as HTMLElement).focus({ preventScroll: true })
}
watch(() => route.fullPath, scrollToHash)

// Old addresses: /settings/library (a tab that is gone) → its group; a #hash on
// the wrong group (/settings#tmdb, /settings/services#plex) → the group of its card.
function redirectOld() {
  if (form.loading.value) return
  const wanted = wantedTab.value
  const hashGroup = route.hash ? locate(route.hash)?.group : undefined
  let target: SettingsTab | undefined
  if (wanted !== undefined && !isSettingsTab(wanted)) target = hashGroup ?? legacyGroup(wanted)
  else if (hashGroup && hashGroup !== wanted) target = hashGroup
  // A group this profile does not have (a viewer opening /settings/system) is shown as their first.
  if (target && !visibleGroups.value.includes(target)) target = undefined
  if (target && target !== wanted) void router.replace({ path: `/settings/${target}`, query: route.query, hash: route.hash })
  else if (wanted !== undefined && !isSettingsTab(wanted) && !legacyGroup(wanted)) void router.replace({ path: `/settings/${activeGroup.value}`, hash: route.hash })
  else if (wanted !== undefined && isSettingsTab(wanted) && !visibleGroups.value.includes(wanted)) void router.replace({ path: `/settings/${activeGroup.value}`, hash: route.hash })
}
watch(() => [route.params.tab, route.hash, form.loading.value, visibleGroups.value.length], redirectOld, { immediate: true })

// Leaving with unsaved changes asks in DreamHub's own dialog (the browser's
// confirm() looks foreign and cannot be translated); the answer resolves the
// router's pending navigation.
const leaveAsk = ref<((stay: boolean) => void) | null>(null)
const leavePanel = ref<HTMLElement | null>(null)
useFocusTrap(leavePanel, { active: () => leaveAsk.value !== null, onEscape: () => answerLeave(true) })
watch(leaveAsk, async (now) => {
  if (!now) return
  await nextTick()
  leavePanel.value?.querySelector<HTMLElement>('[data-test="leave-stay"]')?.focus()
})
function answerLeave(stay: boolean) {
  const resolve = leaveAsk.value
  leaveAsk.value = null
  resolve?.(stay)
}
onBeforeRouteLeave(() => {
  if (!anyDirty.value) return true
  return new Promise<boolean>((resolve) => {
    leaveAsk.value = (stay) => resolve(!stay)
  })
})
function onBeforeUnload(e: BeforeUnloadEvent) {
  if (anyDirty.value) e.preventDefault()
}

onMounted(async () => {
  window.addEventListener('beforeunload', onBeforeUnload)
  narrowQuery?.addEventListener('change', onNarrow)
  await Promise.all([form.load(), loadConnectors()])
  await nextTick()
  await scrollToHash()
})
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', onBeforeUnload)
  narrowQuery?.removeEventListener('change', onNarrow)
})
</script>
