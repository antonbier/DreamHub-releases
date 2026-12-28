<!--
  The Help panel (docs/archive/PLAN_AFTER_0.11.md, H1): the user guide beside the page,
  so nobody has to leave what they are doing to read how it works. It opens at
  the section of the current page (src/lib/helpTopics.ts), has a search over the
  whole guide, a few "Try it" examples that open an existing page with the start
  filled in, and a way to ask the assistant about what is on screen. Docked at
  the inline end on desktop, an overlay drawer below 900px, like the remote
  panel (the two never share the screen: opening one closes the other).
-->
<template>
  <template v-if="isOpen">
    <div class="fixed inset-0 z-20 hidden bg-black/50 below-md:block" @click="close" />
    <aside
      id="help-panel"
      :aria-label="t('help.title')"
      class="z-30 flex w-[380px] shrink-0 flex-col border-s border-line bg-side below-md:fixed below-md:inset-y-0 below-md:inset-e-0 below-md:w-[min(420px,100%)]"
      @keydown.esc.stop="close"
    >
      <div class="flex h-14 shrink-0 items-center gap-2 border-b border-line px-3">
        <Icon name="help" :size="18" class="text-muted" />
        <h2 class="flex-1 truncate text-[14px] font-semibold">{{ t('help.title') }}</h2>
        <button type="button" class="flex h-8 w-8 items-center justify-center rounded-sm text-muted hover:bg-tile-2 hover:text-text" :aria-label="t('help.close')" @click="close">
          <Icon name="close" :size="18" />
        </button>
      </div>

      <div class="shrink-0 border-b border-line p-3">
        <label class="sr-only" for="help-search">{{ t('help.searchLabel') }}</label>
        <input
          id="help-search"
          ref="searchEl"
          v-model="query"
          type="search"
          autocomplete="off"
          :placeholder="t('help.searchPlaceholder')"
          class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
        />
      </div>

      <div ref="scroller" class="flex-1 overflow-y-auto p-4">
        <p v-if="loading" class="text-[14px] text-muted">{{ t('common.loading') }}</p>
        <div v-else-if="failed" class="text-[14px] text-muted">
          <p>{{ t('help.loadFailed') }}</p>
          <button type="button" class="mt-2 text-accent hover:underline" @click="load">{{ t('common.retry') }}</button>
        </div>

        <template v-else-if="guide">
          <p v-if="guide.lang !== locale.slice(0, 2)" class="mb-3 rounded-sm border border-line bg-tile px-3 py-2 text-[12.5px] text-muted">{{ t('help.fallback') }}</p>

          <!-- search results -->
          <template v-if="query.trim() !== ''">
            <p v-if="results.length === 0" class="text-[14px] text-muted">{{ t('help.noResults', { q: query.trim() }) }}</p>
            <ul v-else class="flex flex-col gap-1" :aria-label="t('help.results')">
              <li v-for="r in results" :key="r.id">
                <button type="button" class="w-full rounded-sm px-2.5 py-2 text-start hover:bg-tile-2" @click="show(r.id)">
                  <span class="block text-[11.5px] uppercase tracking-wide text-faint">{{ r.chapter }}</span>
                  <span class="block text-[14px] font-semibold text-text">{{ r.title }}</span>
                  <span class="block text-[12.5px] text-muted">{{ r.snippet }}</span>
                </button>
              </li>
            </ul>
          </template>

          <!-- one section -->
          <template v-else-if="current">
            <button type="button" class="mb-3 flex items-center gap-1 text-[13px] text-accent hover:underline" @click="allTopics">
              <Icon name="chevron-left" :size="14" class="rtl:rotate-180" />{{ t('help.allTopics') }}
            </button>
            <p class="text-[11.5px] uppercase tracking-wide text-faint">{{ current.chapter }}</p>
            <h3 ref="articleHeading" tabindex="-1" class="mb-3 text-[18px] font-semibold text-text outline-none">{{ current.section.title }}</h3>

            <div v-if="examples.length > 0" class="mb-4 rounded-sm border border-line bg-tile p-3">
              <p class="mb-2 text-[12.5px] font-semibold text-text">{{ t('help.tryIt') }}</p>
              <p class="mb-2 text-[12.5px] text-muted">{{ t('help.tryItNote') }}</p>
              <div class="flex flex-wrap gap-2">
                <button v-for="ex in examples" :key="ex.id" type="button" class="btn-secondary" @click="tryExample(ex)">{{ t(ex.label) }}</button>
              </div>
            </div>

            <HelpBody :markdown="current.section.body" />

            <div class="mt-5 flex flex-wrap items-center gap-3 border-t border-line pt-3">
              <button v-if="canAsk" type="button" class="text-[13px] text-accent hover:underline" @click="ask">{{ t('help.ask') }}</button>
            </div>
            <div class="mt-3 flex items-center justify-between gap-2 text-[13px]">
              <button v-if="neighbours.prev" type="button" class="flex items-center gap-1 text-accent hover:underline" @click="show(neighbours.prev.id)"><Icon name="chevron-left" :size="14" class="rtl:rotate-180" />{{ neighbours.prev.title }}</button>
              <span v-else />
              <button v-if="neighbours.next" type="button" class="flex items-center gap-1 text-accent hover:underline" @click="show(neighbours.next.id)">{{ neighbours.next.title }}<Icon name="chevron-right" :size="14" class="rtl:rotate-180" /></button>
            </div>
          </template>

          <!-- the index -->
          <template v-else>
            <p class="mb-3 text-[13.5px] text-muted">{{ t('help.intro') }}</p>
            <section v-for="c in guide.chapters" :key="c.id" class="mb-4">
              <h3 class="mb-1 text-[12px] font-semibold uppercase tracking-wide text-faint">{{ c.title }}</h3>
              <ul>
                <li v-for="s in c.sections" :key="s.id">
                  <button type="button" class="w-full rounded-sm px-2.5 py-1.5 text-start text-[14px] text-text hover:bg-tile-2" @click="show(s.id)">{{ s.title }}</button>
                </li>
              </ul>
            </section>
            <!-- Also here, because the profile menu is not shown with one profile and no password. -->
            <div class="mt-2 flex flex-wrap gap-2 border-t border-line pt-3">
              <button type="button" class="btn-secondary btn-sm" data-test="help-tour" @click="startTour">{{ t('userMenu.tour') }}</button>
              <button type="button" class="btn-secondary btn-sm" data-test="help-whatsnew" @click="showWhatsNew">{{ t('userMenu.whatsNew') }}</button>
            </div>
          </template>
        </template>
      </div>
    </aside>
  </template>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import HelpBody from './HelpBody.vue'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { useHelp } from '@/composables/useHelp'
import { plain } from '@/lib/helpMarkdown'
import { EXAMPLES, topicFor, type HelpExample } from '@/lib/helpTopics'
import { useTour, useWhatsNew } from '@/composables/useTour'
import { useRemoteStore } from '@/stores/remote'
import type { HelpGuide, HelpSection } from '@/api/types'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const { can } = useAuth()
const remote = useRemoteStore()
const { isOpen, request, close: closePanel } = useHelp()

const guide = ref<HelpGuide | null>(null)
const loading = ref(false)
const failed = ref(false)
const query = ref('')
const current = ref<{ chapter: string; section: HelpSection } | null>(null)
const searchEl = ref<HTMLInputElement | null>(null)
const scroller = ref<HTMLElement | null>(null)
const articleHeading = ref<HTMLElement | null>(null)

const tour = useTour()
const whatsNew = useWhatsNew()
function startTour() {
  closePanel()
  tour.start()
}
function showWhatsNew() {
  closePanel()
  whatsNew.open()
}

const canAsk = computed(() => can('assistant.use'))

async function load() {
  loading.value = true
  failed.value = false
  try {
    guide.value = await api.help(locale.value)
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

// The guide's sections in reading order, with the words the search looks in.
const flat = computed(() =>
  (guide.value?.chapters ?? []).flatMap((c) => c.sections.map((s) => ({ id: s.id, chapter: c.title, section: s, text: plain(s.body) }))),
)

function find(id: string) {
  const hit = flat.value.find((f) => f.id === id)
  return hit ? { chapter: hit.chapter, section: hit.section } : null
}

// `focusArticle`: a result, a neighbour link or the opening request moves focus to the
// article's heading, so the button that was activated going away does not drop it on the
// page (F-086); Escape then still reaches the panel.
function show(id: string, focusArticle = true) {
  const hit = find(id)
  if (!hit) return
  query.value = ''
  current.value = hit
  void nextTick(() => {
    scroller.value?.scrollTo({ top: 0 })
    if (focusArticle) articleHeading.value?.focus({ preventScroll: true })
  })
}
function allTopics() {
  current.value = null
  void nextTick(() => searchEl.value?.focus())
}

const neighbours = computed(() => {
  const i = flat.value.findIndex((f) => f.id === current.value?.section.id)
  return { prev: i > 0 ? flat.value[i - 1].section : null, next: i >= 0 && i < flat.value.length - 1 ? flat.value[i + 1].section : null }
})

const results = computed(() => {
  const words = query.value.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return []
  return flat.value
    .map((f) => {
      const title = f.section.title.toLowerCase()
      const alias = te(`help.aliases.${f.id}`) ? t(`help.aliases.${f.id}`).toLowerCase() : ''
      const body = f.text.toLowerCase()
      if (!words.every((w) => title.includes(w) || alias.includes(w) || body.includes(w))) return null
      const inTitle = words.every((w) => title.includes(w) || alias.includes(w))
      const at = body.indexOf(words[0])
      const snippet = at < 0 ? f.text.slice(0, 120) : (at > 40 ? '…' : '') + f.text.slice(Math.max(0, at - 40), at + 100) + '…'
      return { id: f.id, title: f.section.title, chapter: f.chapter, snippet, rank: inTitle ? 0 : 1 }
    })
    .filter((r): r is NonNullable<typeof r> => r !== null)
    .sort((a, b) => a.rank - b.rank)
    .slice(0, 20)
})

const examples = computed<HelpExample[]>(() => (current.value ? (EXAMPLES[current.value.section.id] ?? []) : []))

function tryExample(ex: HelpExample) {
  void router.push(ex.to((k) => t(k)))
  if (matchMedia('(max-width: 900px)').matches) close()
}
function ask() {
  if (!current.value) return
  void router.push({ path: '/discovery', query: { tab: 'assistant', q: t('help.askText', { topic: current.value.section.title }) } })
  if (matchMedia('(max-width: 900px)').matches) close()
}

function close() {
  closePanel()
  void nextTick(() => document.getElementById('help-toggle')?.focus())
}

// Opening: the page's own section (or the one that was asked for), the search box ready.
watch(isOpen, async (open) => {
  if (!open) return
  remote.setPanelOpen(false) // two docked panels would leave the page no room
  query.value = ''
  current.value = null
  if (!guide.value || guide.value.lang !== locale.value.slice(0, 2)) await load()
  show(request.value ?? topicFor(route.path, route.query.tab), false)
  await nextTick()
  searchEl.value?.focus()
})
// A language switch while it is open: read the guide again, stay on the section.
watch(locale, async () => {
  if (!isOpen.value) return
  const id = current.value?.section.id
  await load()
  if (id) show(id, false)
})
watch(
  () => remote.panelOpen,
  (open) => {
    if (open && isOpen.value) closePanel()
  },
)
</script>
