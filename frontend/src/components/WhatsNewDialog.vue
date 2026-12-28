<!--
  Shown once after an update, instead of sending people to the changelog: the
  few things in this release that matter to them, in plain words. The version
  last seen is kept in this browser; a first visit only remembers it, so a new
  install does not greet people with a list of changes they never had to
  learn. The full changelog stays in Settings → About.
-->
<template>
  <div v-if="entry" class="fixed inset-0 z-40 flex items-center justify-center bg-black/50 p-4" @click.self="close">
    <div ref="panel" role="dialog" aria-modal="true" tabindex="-1" :aria-label="t('whatsNew.title')" class="flex max-h-[88vh] w-full max-w-[560px] flex-col overflow-hidden rounded-lg border border-line bg-tile shadow-lg" data-test="whatsnew">
      <header class="border-b border-line-soft bg-tile-2 px-6 pb-4 pt-5">
        <div class="flex items-start gap-3">
          <div class="min-w-0 flex-1">
            <span class="inline-block rounded-full bg-accent px-2.5 py-0.5 text-[12px] font-semibold text-bg">{{ shown }}</span>
            <h2 class="mt-2 text-[21px] font-bold text-text">{{ t('whatsNew.title') }}</h2>
            <p class="mt-0.5 text-[13.5px] text-muted">{{ t(fromMenu ? 'whatsNew.leadMenu' : 'whatsNew.lead', { version: shown }) }}</p>
          </div>
          <button type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile" :aria-label="t('whatsNew.ok')" @click="close"><Icon name="close" :size="16" /></button>
        </div>
      </header>
      <div class="overflow-y-auto px-6 py-4">
        <template v-for="(part, pi) in [shownItems, hiddenItems]" :key="pi">
          <div v-if="pi === 0 || (more && part.length)" :class="pi === 1 ? 'mt-4' : ''">
            <section v-for="g in part" :key="g.group + pi" class="mb-4 last:mb-0">
              <h3 class="mb-2 text-[11.5px] font-semibold uppercase tracking-wide text-muted">{{ t(`whatsNew.groups.${g.group}`) }}</h3>
              <ul class="flex flex-col gap-3">
                <li v-for="id in g.ids" :key="id" class="flex gap-3">
                  <span class="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-field text-accent" aria-hidden="true"><Icon :name="ICONS[id] ?? 'info'" :size="18" /></span>
                  <div class="min-w-0">
                    <p class="text-[14.5px] font-semibold text-text">{{ t(`whatsNew.${key}.${id}.title`) }}</p>
                    <p class="text-[13.5px] leading-snug text-muted">{{ t(`whatsNew.${key}.${id}.text`) }}</p>
                  </div>
                </li>
              </ul>
            </section>
          </div>
        </template>
        <button v-if="hiddenCount" type="button" class="mt-1 text-[13px] text-accent hover:underline" :aria-expanded="more" data-test="whatsnew-more" @click="more = !more">
          {{ more ? t('whatsNew.less') : t('whatsNew.more', { n: hiddenCount }) }}
        </button>
        <p class="mt-3 text-[12.5px] text-muted">{{ t('whatsNew.fixes') }}</p>
        <div class="mt-5 flex items-center gap-3 rounded-md border border-accent bg-bg p-3">
          <Icon name="help" :size="22" class="shrink-0 text-accent" />
          <p class="min-w-0 flex-1 text-[13px] text-muted">{{ t('whatsNew.tourHint') }}</p>
          <button type="button" class="btn-primary btn-sm shrink-0" data-test="whatsnew-tour" @click="startTour">{{ t('whatsNew.tour') }}</button>
        </div>
      </div>
      <footer class="flex flex-wrap items-center gap-3 border-t border-line-soft px-6 py-3">
        <button ref="okEl" type="button" class="btn-primary" data-test="whatsnew-close" @click="close">{{ t('whatsNew.ok') }}</button>
        <a :href="RELEASES_URL" target="_blank" rel="noopener" class="text-[13px] text-accent hover:underline" data-test="whatsnew-all">{{ t('whatsNew.all') }}</a>
      </footer>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import { api } from '@/api/client'
import { useFocusTrap } from '@/composables/useFocusTrap'
import { useTour, useWhatsNew } from '@/composables/useTour'
import { SEEN_KEY, WHATS_NEW, itemsOf, whatsNewFor, type WhatsNewEntry } from '@/lib/whatsNew'

// The list of every change is the public release page; Settings → System only shows it for a newer version.
const ICONS: Record<string, string> = { gallery: 'dashboard', tour: 'help', feeds: 'stream', tuner: 'laptop', recordings: 'recordings', docker: 'system', quieter: 'library', netcast: 'globe', channels: 'list' }
const RELEASES_URL = 'https://github.com/antonbier/DreamHub-releases/releases'
const { t } = useI18n()
const entry = ref<WhatsNewEntry | undefined>()
const version = ref('')
const shown = ref('')
// Opened from the menu, nothing was just updated: the lead must not say so.
const fromMenu = ref(false)
const panel = ref<HTMLElement | null>(null)
// Where the focus was before the dialog opened (the profile menu's entry, say).
let returnFocus: HTMLElement | null = null
// A modal: Tab stays inside it and Esc closes it wherever the focus is.
useFocusTrap(panel, { active: () => !!entry.value, onEscape: () => close() })
// The first `open` items in full, the rest behind "Show more"; each part regrouped by its group.
const more = ref(false)
function regroup(list: { group: string; id: string }[]) {
  const out: { group: string; ids: string[] }[] = []
  for (const x of list) {
    const last = out[out.length - 1]
    if (last && last.group === x.group) last.ids.push(x.id)
    else out.push({ group: x.group, ids: [x.id] })
  }
  return out
}
const flat = computed(() => (entry.value ? itemsOf(entry.value) : []))
const shownItems = computed(() => regroup(flat.value.slice(0, entry.value?.open ?? flat.value.length)))
const hiddenItems = computed(() => regroup(flat.value.slice(entry.value?.open ?? flat.value.length)))
const hiddenCount = computed(() => Math.max(0, flat.value.length - (entry.value?.open ?? flat.value.length)))
const key = computed(() => (entry.value ? entry.value.release.replace('.', '_') : ''))

function read(): string | null {
  try { return localStorage.getItem(SEEN_KEY) } catch { return null }
}
function write(v: string) {
  try { localStorage.setItem(SEEN_KEY, v) } catch { /* shown again next time */ }
}
// The release without a suffix: "0.15.0~rc5" and "0.15.0" are the same to a person.
const clean = (v: string) => v.replace(/[~+-].*$/, '')

onMounted(async () => {
  try {
    version.value = (await api.health()).version
    if (!version.value) return
    const seen = read()
    write(clean(version.value))
    if (seen === null || seen === clean(version.value)) return // first visit, or nothing new
    await show(false)
  } catch { /* a convenience: never an error on the page */ }
})

const tour = useTour()
function startTour() {
  close()
  tour.start()
}

// Also from the profile menu: this release's entry, or the newest one there is.
async function show(fallback = true) {
  fromMenu.value = fallback
  const e = whatsNewFor(version.value) ?? (fallback ? WHATS_NEW[WHATS_NEW.length - 1] : undefined)
  if (!e) return
  shown.value = clean(version.value)
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  more.value = false
  entry.value = e
  await nextTick()
  // The dialog itself, not its last button: on a phone the long list would scroll
  // past its own title to reach the button.
  panel.value?.focus()
}
watch(() => useWhatsNew().state.requested, () => void show())

function close() {
  entry.value = undefined
  const back = returnFocus
  returnFocus = null
  void nextTick(() => { if (back?.isConnected) back.focus() })
}
</script>
