<!--
  Settings → TV: the card for the native TV screens of the Enigma2 plugin
  (docs/PLAN_TV.md, T-D10). The six tv.* fields are hidden from the generic
  form on purpose; this card edits them through the page's settings form (so
  drafts, errors and the unsaved-changes guard work like every other section)
  and shows what will change, before and after, before it saves.
-->
<template>
  <section class="rounded-sm border border-line bg-tile p-5" data-testid="tv-card">
    <h2 data-fold-title class="text-[15.5px] font-semibold">{{ sectionTitle(section) }}</h2>
    <p class="mt-1 text-[13px] text-muted">{{ t('settings.tv.intro') }}</p>

    <div class="mt-4 flex flex-col gap-4">
      <h3 class="text-[14px] font-semibold">{{ t('settings.tv.signin') }}</h3>

      <div class="grid grid-cols-[220px_1fr] items-start gap-4 below-md:grid-cols-1 below-md:gap-1.5">
        <label for="tv-profile" class="pt-1.5 text-[14px] text-muted">{{ t('settings.tv.profile') }}</label>
        <div>
          <select id="tv-profile" class="rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" :value="String(draft('tv.profile') ?? 0)" data-testid="tv-profile" @change="set('tv.profile', Number(($event.target as HTMLSelectElement).value))">
            <option value="0">{{ t('settings.tv.profileOnly') }}</option>
            <option v-for="p in profiles" :key="p.id" :value="String(p.id)">{{ p.name }}</option>
          </select>
          <p class="mt-1 text-[12.5px] text-faint">{{ t('settings.tv.profileHint') }}</p>
        </div>
      </div>

      <label class="flex items-start gap-3 text-[14px]">
        <input type="checkbox" class="mt-1" :checked="Boolean(draft('tv.autoSignIn'))" data-testid="tv-autoSignIn" @change="set('tv.autoSignIn', ($event.target as HTMLInputElement).checked)" />
        <span>{{ t('settings.tv.autoSignIn') }}<span class="block text-[12.5px] text-faint">{{ t('settings.tv.autoSignInHint') }}</span></span>
      </label>

      <div class="grid grid-cols-[220px_1fr] items-start gap-4 below-md:grid-cols-1 below-md:gap-1.5">
        <label for="tv-pinRemember" class="pt-1.5 text-[14px] text-muted">{{ t('settings.tv.pinRemember') }}</label>
        <div>
          <input id="tv-pinRemember" type="number" min="0" max="720" class="w-24 rounded-sm border bg-field px-2.5 py-1.5 text-[14px] text-text" :class="errorOf('tv.pinRemember') ? 'border-warn' : 'border-line'" :value="draft('tv.pinRemember') as number" data-testid="tv-pinRemember" @input="setNumber('tv.pinRemember', $event)" />
          <p class="mt-1 text-[12.5px]" :class="errorOf('tv.pinRemember') ? 'text-warn' : 'text-faint'">{{ errorOf('tv.pinRemember') || t('settings.tv.pinRememberHint') }}</p>
        </div>
      </div>

      <h3 class="mt-2 text-[14px] font-semibold">{{ t('settings.tv.playback') }}</h3>

      <label class="flex items-start gap-3 text-[14px]">
        <input type="checkbox" class="mt-1" :checked="Boolean(draft('tv.nextEpisode'))" data-testid="tv-nextEpisode" @change="set('tv.nextEpisode', ($event.target as HTMLInputElement).checked)" />
        <span>{{ t('settings.tv.nextEpisode') }}</span>
      </label>

      <div v-if="draft('tv.nextEpisode')" class="grid grid-cols-[220px_1fr] items-start gap-4 below-md:grid-cols-1 below-md:gap-1.5">
        <label for="tv-nextEpisodeWait" class="pt-1.5 text-[14px] text-muted">{{ t('settings.tv.nextEpisodeWait') }}</label>
        <div>
          <input id="tv-nextEpisodeWait" type="number" min="3" max="60" class="w-24 rounded-sm border bg-field px-2.5 py-1.5 text-[14px] text-text" :class="errorOf('tv.nextEpisodeWait') ? 'border-warn' : 'border-line'" :value="draft('tv.nextEpisodeWait') as number" data-testid="tv-nextEpisodeWait" @input="setNumber('tv.nextEpisodeWait', $event)" />
          <p class="mt-1 text-[12.5px]" :class="errorOf('tv.nextEpisodeWait') ? 'text-warn' : 'text-faint'">{{ errorOf('tv.nextEpisodeWait') || t('settings.tv.nextEpisodeWaitHint') }}</p>
        </div>
      </div>

      <label class="flex items-start gap-3 text-[14px]">
        <input type="checkbox" class="mt-1" :checked="Boolean(draft('tv.confirmExit'))" data-testid="tv-confirmExit" @change="set('tv.confirmExit', ($event.target as HTMLInputElement).checked)" />
        <span>{{ t('settings.tv.confirmExit') }}<span class="block text-[12.5px] text-faint">{{ t('settings.tv.confirmExitHint') }}</span></span>
      </label>

      <label class="flex items-start gap-3 text-[14px]">
        <input type="checkbox" class="mt-1" :checked="Boolean(draft('tv.largeText'))" data-testid="tv-largeText" @change="set('tv.largeText', ($event.target as HTMLInputElement).checked)" />
        <span>{{ t('settings.tv.largeText') }}<span class="block text-[12.5px] text-faint">{{ t('settings.tv.largeTextHint') }}</span></span>
      </label>

      <h3 class="mt-2 text-[14px] font-semibold">{{ t('settings.tv.assistant') }}</h3>

      <label class="flex items-start gap-3 text-[14px]">
        <input type="checkbox" class="mt-1" :checked="Boolean(draft('tv.forYouAI'))" data-testid="tv-forYouAI" @change="set('tv.forYouAI', ($event.target as HTMLInputElement).checked)" />
        <span>{{ t('settings.tv.forYouAI') }}<span class="block text-[12.5px] text-faint">{{ t('settings.tv.forYouAIHint') }}</span></span>
      </label>
    </div>

    <TvHomePanel :form="form" />

    <div v-if="dirty && !previewing" class="mt-5 flex items-center gap-3 border-t border-line-soft pt-4">
      <button type="button" class="btn-primary" data-testid="tv-review" @click="previewing = true">{{ t('settings.tv.review') }}</button>
      <button type="button" class="text-[13px] text-muted hover:text-text" data-testid="tv-cancel" @click="cancel">{{ t('settings.page.cancel') }}</button>
      <span class="text-[12.5px] text-faint">{{ t('settings.page.unsavedChanges') }}</span>
    </div>

    <PlanPreview v-if="dirty && previewing" class="mt-5" :plan="PLAN" :confirm-label="t('settings.page.save')" :busy="saving" :error="saveError" data-testid="tv-preview" @confirm="save" @cancel="previewing = false">
      <p class="mb-1.5">{{ t('settings.tv.previewIntro') }}</p>
      <ul class="flex flex-col gap-1">
        <li v-for="c in changes" :key="c.key" data-testid="tv-change">
          <span class="text-muted">{{ c.label }}:</span> {{ c.before }} <span class="inline-block rtl:-scale-x-100" aria-hidden="true">→</span> <span class="font-semibold">{{ c.after }}</span>
        </li>
      </ul>
    </PlanPreview>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import PlanPreview from '@/components/PlanPreview.vue'
import TvHomePanel from '@/components/settings/TvHomePanel.vue'
import { api } from '@/api/client'
import { useSettingsText } from '@/composables/useSettingsText'
import type { useSettingsForm } from '@/composables/useSettingsForm'
import type { Plan, Profile, SettingSection } from '@/api/types'

const props = defineProps<{
  section: SettingSection
  form: ReturnType<typeof useSettingsForm>
}>()

const { t } = useI18n()
const { sectionTitle, fieldError } = useSettingsText()

// PlanPreview wants a plan; a setting change has no server plan (own state saves directly), so an empty one.
const PLAN: Plan = { id: '', action: 'tv.settings', createdAt: '', expiresAt: '', changes: [], warnings: [] }

const profiles = ref<Profile[]>([])
const previewing = ref(false)
const saving = ref(false)
const saveError = ref('')

onMounted(async () => {
  try {
    profiles.value = (await api.profiles.list()).profiles
  } catch {
    profiles.value = []
  }
})

const dirty = computed(() => props.form.sectionDirty(props.section))
// The preview closes by itself when nothing is left to save (Cancel elsewhere).
watch(dirty, (d) => {
  if (!d) previewing.value = false
})

function draft(key: string): unknown {
  return props.form.drafts[key]
}
function set(key: string, value: unknown) {
  props.form.setValue(key, value)
}
// An emptied box is "back to the default" (useSettingsForm sends null for it).
function setNumber(key: string, e: Event) {
  const v = (e.target as HTMLInputElement).value
  set(key, v === '' ? '' : Number(v))
}
function errorOf(key: string): string {
  const e = props.form.errors[key]
  return e ? fieldError(e) : ''
}

const MEDIATHEK_TABS = ['films', 'series', 'recordings', 'continue', 'watchlist']
// the tabs the TV really hides: unknown ids are ignored, all five stored means none (the TV keeps every tab)
function hiddenTabIds(v: string): string[] {
  const ids = MEDIATHEK_TABS.filter((x) => v.split(',').map((y) => y.trim()).includes(x))
  return ids.length >= MEDIATHEK_TABS.length ? [] : ids
}

function show(key: string, value: unknown): string {
  switch (key) {
    case 'tv.profile': {
      const id = Number(value ?? 0)
      return id === 0 ? t('settings.tv.profileOnly') : (profiles.value.find((p) => p.id === id)?.name ?? `#${id}`)
    }
    case 'tv.pinRemember':
      return Number(value) === 0 ? t('settings.tv.alwaysAsk') : t('settings.tv.hours', { n: Number(value) })
    case 'tv.nextEpisodeWait':
      return t('settings.tv.seconds', { n: Number(value) })
    case 'tv.home.parts':
      return String(value ?? '') === '' ? t('settings.tv.off') : String(value).split(',').map((p) => t(`settings.tv.part_${p}`)).join(', ')
    case 'tv.home.tiles':
      return String(value ?? '') === '' ? t('settings.tv.tileAll') : String(value).split(',').map((x) => (x === 'recording' || x === 'evening' || x === 'phone' ? t(`settings.tv.tile_${x}`) : x.startsWith('app-') ? x.slice(4) : t(`settings.tv.target_${x.replace(':', '_')}`))).join(', ')
    case 'tv.mediathek.hidden': {
      const ids = hiddenTabIds(String(value ?? ''))
      return ids.length === 0 ? t('settings.tv.tabsAllShown') : ids.map((x) => t(`settings.tv.target_mediathek_${x}`)).join(', ')
    }
    default:
      return typeof value === 'boolean' ? t(value ? 'settings.tv.on' : 'settings.tv.off') : String(value ?? '')
  }
}

const changes = computed(() =>
  props.section.fields
    .filter((f) => props.form.isDirty(f.key))
    .map((f) => {
      // An emptied number goes back to its default.
      const after = props.form.drafts[f.key] === '' || props.form.drafts[f.key] == null ? f.default : props.form.drafts[f.key]
      return { key: f.key, label: t(f.label), before: show(f.key, f.value), after: show(f.key, after) }
    }),
)

function cancel() {
  props.form.cancelSection(props.section)
  previewing.value = false
}

async function save() {
  saving.value = true
  saveError.value = ''
  try {
    await props.form.saveSection(props.section)
    previewing.value = false
  } catch {
    // Field errors are already in form.errors and shown by the fields.
    saveError.value = t('settings.tv.saveFailed')
  } finally {
    saving.value = false
  }
}
</script>
