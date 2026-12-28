<!--
  The optional guided tour (started from "What's new" or the profile menu): a
  small card at the bottom of the screen that takes the person page by page
  through what DreamHub does. It never blocks the page and can be ended at
  every step — the button, Esc or the cross. Nothing is changed by it.
-->
<template>
  <div v-if="tour.state.active && steps.length" class="fixed inset-x-0 bottom-4 z-40 flex justify-center px-4" data-test="tour">
    <div ref="card" role="dialog" aria-modal="false" :aria-label="t('tour.label')" tabindex="-1" class="w-full max-w-[520px] rounded-lg border border-accent bg-tile p-4 shadow-lg below-sm:max-h-[40vh] below-sm:overflow-y-auto below-sm:p-3">
      <div class="flex items-start gap-3">
        <div class="min-w-0 flex-1">
          <p class="text-[12px] text-faint">{{ t('tour.progress', { n: index + 1, total: steps.length }) }}</p>
          <h2 class="mt-0.5 text-[16px] font-semibold text-text">{{ t(`tour.${current.id}.title`) }}</h2>
        </div>
        <button type="button" class="shrink-0 rounded-sm p-1 text-muted hover:bg-tile-2" :aria-label="t('tour.end')" data-test="tour-x" @click="end"><Icon name="close" :size="16" /></button>
      </div>
      <p class="mt-1 text-[13.5px] text-muted">{{ t(`tour.${current.id}.text`) }}</p>
      <p v-if="menuHint" class="mt-2 text-[12.5px] text-faint" data-test="tour-menuhint">{{ t('tour.menuHint') }}</p>
      <p class="mt-2 rounded-sm bg-bg p-2 text-[13px] text-text"><span class="font-semibold text-accent">{{ t('tour.adds') }}:</span> {{ t(`tour.${current.id}.adds`) }}</p>
      <div class="mt-3 flex flex-wrap items-center gap-2">
        <button type="button" class="btn-primary btn-sm" data-test="tour-next" @click="next">{{ last ? t('tour.finish') : t('tour.next') }}</button>
        <button v-if="index > 0" type="button" class="btn-secondary btn-sm" data-test="tour-back" @click="go(index - 1)">{{ t('tour.back') }}</button>
        <button v-if="!last" type="button" class="ms-auto rounded-sm px-2 py-1 text-[13px] text-muted hover:text-text" data-test="tour-end" @click="end">{{ t('tour.end') }}</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import { useTour } from '@/composables/useTour'
import { TOUR_STEPS, type TourStep } from '@/lib/tour'

const { t } = useI18n()
const router = useRouter()
const tour = useTour()
const steps = ref<TourStep[]>([])
const index = ref(0)
const card = ref<HTMLElement | null>(null)
// On a narrow screen the menu is a drawer that is closed, so nothing can be
// highlighted in it: the card says where this page is instead.
const menuHint = computed(() => !!current.value && current.value.route !== '/' && (window.matchMedia?.('(max-width: 899px)').matches ?? false))
const current = computed(() => steps.value[index.value])
const last = computed(() => index.value >= steps.value.length - 1)

// The pages this profile can reach: the ones with a link in the menu.
function reachable(): TourStep[] {
  return TOUR_STEPS.filter((s) => s.route === '/' || document.querySelector(`nav a[href="${s.route}"], aside a[href="${s.route}"]`))
}

function mark() {
  document.querySelectorAll('[data-tour-target]').forEach((el) => el.removeAttribute('data-tour-target'))
  const s = current.value
  if (!s) return
  document.querySelector(`nav a[href="${s.route}"], aside a[href="${s.route}"]`)?.setAttribute('data-tour-target', '')
}

async function go(i: number) {
  index.value = i
  const s = current.value
  if (s && router.currentRoute.value.path !== s.route) await router.push(s.route)
  await nextTick()
  mark()
}
const next = () => (last.value ? end() : go(index.value + 1))
function end() {
  tour.end()
}

watch(
  () => tour.state.active,
  async (on) => {
    if (on) {
      steps.value = reachable()
      await go(0)
      card.value?.focus()
    } else {
      document.querySelectorAll('[data-tour-target]').forEach((el) => el.removeAttribute('data-tour-target'))
    }
  },
)
// A route change the tour did not make (browser Back or Forward, a link in the
// page, the menu): the card follows the page it is on when that is one of its
// steps, and the tour ends when it is not — it never describes another page (W55).
function stepFor(path: string): number {
  return steps.value.findIndex((s) => (s.route === '/' ? path === '/' : path === s.route || path.startsWith(s.route + '/')))
}
watch(
  () => router.currentRoute.value.path,
  async (path) => {
    if (!tour.state.active || !current.value) return
    const s = current.value
    if (path === s.route || (s.route !== '/' && path.startsWith(s.route + '/'))) return // the step's own page
    const at = stepFor(path)
    if (at < 0) return end()
    index.value = at
    await nextTick()
    mark()
  },
)
// Esc ends the tour wherever the focus is: a step moves to another page, and the
// focus is not on the card any more.
function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && tour.state.active && !e.defaultPrevented) end()
}
onMounted(() => document.addEventListener('keydown', onKey))
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKey)
  tour.end()
})
</script>

<style>
[data-tour-target] {
  outline: 2px solid var(--color-accent);
  outline-offset: 2px;
  border-radius: 6px;
}
</style>
