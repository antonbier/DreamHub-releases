// What is still open to set up (docs/archive/PLAN_AFTER_0.11.md, H3), for the
// "First steps" card on the start page. Every tick is a real answer from the
// box (profiles, boxes, the AI provider, rules, internet-channel sources, the
// menu's own "not set up yet", whether the guide was opened); nothing about it
// is stored except that a person put the card away (a hidden setting on the
// box). A check that cannot be asked, because the page is off or the profile
// may not look, leaves its step out instead of showing a false open one.
import { computed, ref } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { api } from '@/api/client'
import { useHelp } from '@/composables/useHelp'
import { useNavigationStore } from '@/stores/navigation'

const HIDDEN_KEY = 'general.firstStepsHidden'

export interface FirstStep {
  id: 'record' | 'profiles' | 'boxes' | 'ai' | 'automation' | 'iptv' | 'library' | 'help'
  done: boolean
  /** Where "Open" goes; a step without one opens the guide. */
  to?: RouteLocationRaw
}

const steps = ref<FirstStep[]>([])
const loaded = ref(false)
const hidden = ref(false)
// The last answer that really came from the box, per step. When a later read
// fails, the step keeps that answer: a step does not vanish (and the progress
// does not change from 2/8 to 1/7) because one request failed. A step the
// profile may not see ('off') is a different thing and is left out (W16).
const lastKnown = new Map<FirstStep['id'], FirstStep>()

export function useFirstSteps() {
  const navigation = useNavigationStore()
  const help = useHelp()

  async function load() {
    const has = (path: string) => (navigation.navigation?.sections ?? []).flatMap((s) => s.items).find((i) => i.path === path)
    const [settings, timers, profiles, boxes, ai, rules, providers, servers] = await Promise.allSettled([
      api.settings.get(),
      has('/guide') && has('/timers') ? api.timers() : Promise.reject(new Error('off')),
      api.profiles.list(),
      api.boxes.list(),
      has('/discovery') ? api.ai.status() : Promise.reject(new Error('off')),
      has('/automation') ? api.rules.list() : Promise.reject(new Error('off')),
      has('/iptv') ? api.channels.iptvProviders() : Promise.reject(new Error('off')),
      has('/library') ? api.library.instances() : Promise.reject(new Error('off')),
    ])
    hidden.value = settings.status === 'fulfilled' && settings.value.sections.flatMap((s) => s.fields).some((f) => f.key === HIDDEN_KEY && f.value === true)

    const out: FirstStep[] = []
    // A read that came back builds its step; one that failed keeps the last
    // answer, if there was one; one the profile may not ask leaves it out.
    const put = <T,>(id: FirstStep['id'], r: PromiseSettledResult<T>, build: (v: T) => Omit<FirstStep, 'id'>) => {
      if (r.status === 'fulfilled') {
        const step = { id, ...build(r.value) }
        lastKnown.set(id, step)
        out.push(step)
        return
      }
      if (r.reason instanceof Error && r.reason.message === 'off') {
        lastKnown.delete(id)
        return
      }
      const kept = lastKnown.get(id)
      if (kept) out.push(kept)
    }
    // The one job a newcomer came for comes first (R3-1-02): record something
    // from the TV guide. Ticked while the box has a timer.
    put('record', timers, (v) => ({ done: v.timers.length > 0, to: '/guide' }))
    put('profiles', profiles, (v) => ({ done: v.profiles.length > 1, to: '/settings/profiles' }))
    put('boxes', boxes, (v) => ({ done: v.boxes.length > 1, to: '/settings/boxes' }))
    put('ai', ai, (v) => ({ done: v.configured, to: '/settings/ai' }))
    put('automation', rules, (v) => ({ done: v.rules.length > 0, to: '/automation' }))
    put('iptv', providers, (v) => ({ done: v.providers.length > 0, to: { path: '/iptv', query: { tab: 'providers' } } }))
    // One optional step for the film library: done when a media server (Plex,
    // Jellyfin or Emby) is connected.
    put('library', servers, (v) => ({ done: v.instances.length > 0, to: '/library' }))
    steps.value = out
    loaded.value = true
  }

  const all = computed<FirstStep[]>(() => [...steps.value, { id: 'help', done: help.everOpened.value }])
  const doneCount = computed(() => all.value.filter((s) => s.done).length)
  const allDone = computed(() => loaded.value && all.value.every((s) => s.done))
  // The card is there while something is open and nobody put it away.
  const shown = computed(() => loaded.value && !hidden.value && !allDone.value)

  async function hide() {
    hidden.value = true
    try {
      await api.settings.update({ [HIDDEN_KEY]: true })
    } catch {
      hidden.value = false
    }
  }

  return { steps: all, loaded, hidden, doneCount, allDone, shown, load, hide }
}

/** For tests: back to a card that has not been asked yet. */
export function resetFirstSteps() {
  steps.value = []
  loaded.value = false
  hidden.value = false
  lastKnown.clear()
}
