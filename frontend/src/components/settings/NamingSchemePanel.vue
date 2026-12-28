<!--
  Settings → Recordings: the scheme editor (docs/RENAME_PLAN.md, R7). Drives
  the "media" schema section through the page's settings form, so drafts,
  validation errors and the unsaved-changes guard work like every other
  section. The four naming schemes get chips that put a placeholder at the
  cursor of the field last in focus, presets fill all four (Default, Plex,
  Kodi, AdvancedMovieSelection — the strings come from the backend), and a
  live preview names five real recordings and two examples with the schemes
  as typed. Nothing is renamed and nothing is saved before Save; renaming is
  still the batch rename's preview and confirm.
-->
<template>
  <section class="flex flex-col gap-4" data-testid="naming-schemes">
    <!-- The section's other fields (the ad finding) come first: they were too hidden below the editor -->
    <div v-if="otherFields.length" class="flex flex-col gap-4 rounded-sm border border-line bg-tile p-5">
      <h2 class="text-[15.5px] font-semibold">{{ t('settings.media.adsTitle') }}</h2>
      <SettingsFieldInput
        v-for="f in otherFields"
        :key="f.key"
        :field="f"
        :model-value="form.drafts[f.key]"
        :original="f.value"
        :error="form.errors[f.key]"
        @update:model-value="form.setValue(f.key, $event)"
        @reset="form.resetField(f.key)"
      />
    </div>

    <div class="rounded-sm border border-line bg-tile p-5">
      <h2 class="text-[15.5px] font-semibold">{{ sectionTitle(section) }}</h2>
      <p class="mt-1 text-[13px] text-muted">{{ t('settings.media.editorIntro') }}</p>

      <!-- Presets -->
      <div v-if="presets.length" class="mt-4">
        <h3 class="text-[14px] font-semibold">{{ t('settings.media.presetTitle') }}</h3>
        <p class="mt-0.5 text-[12.5px] text-faint">{{ t('settings.media.presetBody') }}</p>
        <div class="mt-2 flex flex-wrap gap-2">
          <button
            v-for="p in presets"
            :key="p.id"
            type="button"
            class="rounded-sm border px-3 py-1.5 text-[14px]"
            :class="p.id === activePreset ? 'border-accent bg-tile-2 text-text' : 'border-line text-text hover:bg-tile-2'"
            :aria-pressed="p.id === activePreset"
            :data-testid="`preset-${p.id}`"
            @click="applyPreset(p)"
          >
            {{ presetName(p.id) }}
          </button>
        </div>
        <p v-if="activePreset && te(`settings.media.presetHint.${activePreset}`)" class="mt-2 text-[12.5px] text-faint" data-testid="preset-hint">
          {{ t(`settings.media.presetHint.${activePreset}`) }}
        </p>
        <p v-if="filled" class="mt-1 text-[12.5px] text-accent" role="status" data-testid="preset-filled">{{ t('settings.media.presetFilled') }}</p>
      </div>

      <!-- The schemes and placeholders are for people who want their own naming: closed while a preset is in use. -->
      <details class="mt-5" :open="customOpen" data-testid="naming-custom">
      <summary class="cursor-pointer text-[14px] font-semibold" @click.prevent="customToggled = !customOpen">{{ t('settings.media.customise') }}</summary>
      <!-- The four schemes -->
      <div class="mt-4 flex flex-col gap-4">
        <div v-for="s in SCHEMES" :key="s.key" class="grid grid-cols-[220px_1fr] items-start gap-4 below-md:grid-cols-1 below-md:gap-1.5">
          <label :for="`setting-${s.key}`" class="pt-1.5 text-[14px] text-muted">{{ fieldLabel(field(s.key)) }}</label>
          <div class="max-w-[520px]">
            <input
              :id="`setting-${s.key}`"
              :ref="(el) => (inputs[s.key] = el as HTMLInputElement | null)"
              type="text"
              spellcheck="false"
              autocomplete="off"
              class="w-full rounded-sm border bg-field px-2.5 py-1.5 font-mono text-[13.5px] text-text"
              :class="errorOf(s) ? 'border-warn' : active === s.key ? 'border-accent' : 'border-line'"
              :value="(form.drafts[s.key] as string) ?? ''"
              :aria-invalid="Boolean(errorOf(s))"
              :aria-describedby="`hint-${s.key}`"
              :data-testid="`scheme-${s.name}`"
              @focus="active = s.key; customToggled = true"
              @input="form.setValue(s.key, ($event.target as HTMLInputElement).value)"
            />
            <p :id="`hint-${s.key}`" class="mt-1 text-[12.5px]" :class="errorOf(s) ? 'text-warn' : 'text-faint'">
              {{ errorOf(s) || (s.folder ? t('settings.media.folderEmpty') : '') }}
            </p>
            <button v-if="canReset(s.key)" type="button" class="mt-0.5 text-[12.5px] text-accent hover:underline" @click="form.resetField(s.key)">
              {{ t('settings.page.resetField') }}
            </button>
          </div>
        </div>
      </div>

      <!-- Placeholders, put in where the cursor is -->
      <div class="mt-4">
        <h3 class="text-[14px] font-semibold">{{ t('settings.media.chipsTitle') }}</h3>
        <p class="mt-0.5 text-[12.5px] text-faint">{{ t('settings.media.chipsInto', { field: fieldLabel(field(active)) }) }}</p>
        <div class="mt-2 flex flex-wrap gap-1.5">
          <button
            v-for="c in chips"
            :key="c.text"
            type="button"
            class="rounded-sm border border-line px-2 py-1 font-mono text-[12.5px] text-text hover:bg-tile-2"
            :title="t(`settings.media.chip.${c.id}`)"
            :aria-label="`${c.text} — ${t(`settings.media.chip.${c.id}`)}`"
            :data-testid="`chip-${c.id}`"
            @mousedown.prevent
            @click="insert(c)"
          >
            {{ c.text }}
          </button>
        </div>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('settings.media.chipsHint') }}</p>
      </div>
      </details>
    </div>

    <!-- Live preview -->
    <div class="rounded-sm border border-line bg-tile p-5" data-testid="naming-preview">
      <h2 class="text-[15.5px] font-semibold">{{ t('settings.media.previewTitle') }}</h2>
      <p class="mt-1 text-[13px] text-muted">{{ t('settings.media.previewBody') }}</p>
      <p v-if="failed" class="mt-3 text-[13px] text-muted">{{ t('settings.media.previewFailed') }}</p>
      <template v-else-if="preview">
        <ul class="mt-3 flex flex-col" aria-live="polite">
          <li v-for="s in preview.samples" :key="s.path" class="flex flex-col gap-0.5 border-b border-line-soft py-2 text-[13px] last:border-none" data-testid="sample">
            <span class="break-all font-mono text-faint">{{ s.before }}</span>
            <span class="flex items-start gap-1.5">
              <span class="inline-block text-faint rtl:-scale-x-100" aria-hidden="true">→</span>
              <span class="break-all font-mono text-accent"><template v-if="s.folder">{{ s.folder }}/</template>{{ s.after }}</span>
              <span class="ms-auto shrink-0 text-[12px] text-faint">{{ t(`settings.media.kind.${s.kind}`) }}</span>
            </span>
          </li>
        </ul>
        <p v-if="!preview.available" class="mt-3 text-[13px] text-muted" data-testid="preview-off-box">{{ t('settings.media.previewOffBox') }}</p>
        <p v-else-if="!preview.samples.length" class="mt-3 text-[13px] text-muted">{{ t('settings.media.previewNone') }}</p>

        <h3 class="mt-4 text-[14px] font-semibold">{{ t('settings.media.examplesTitle') }}</h3>
        <ul class="mt-1 flex flex-col">
          <li v-for="(s, i) in preview.examples" :key="i" class="flex items-start gap-1.5 border-b border-line-soft py-2 text-[13px] last:border-none" data-testid="example">
            <span class="break-all font-mono text-text"><template v-if="s.folder">{{ s.folder }}/</template>{{ s.after }}</span>
            <span class="ms-auto shrink-0 text-[12px] text-faint">{{ t(`settings.media.kind.${s.kind}`) }}</span>
          </li>
        </ul>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('settings.media.idsHint') }}</p>
      </template>
      <p v-else class="mt-3 text-[13px] text-muted">{{ t('common.loading') }}</p>
    </div>

    <div v-if="form.sectionDirty(section)" class="flex items-center gap-3">
      <button type="button" class="btn-primary" :disabled="saving" data-testid="naming-save" @click="save">
        {{ saving ? t('settings.page.saving') : t('settings.page.save') }}
      </button>
      <button type="button" class="text-[13px] text-muted hover:text-text" :disabled="saving" @click="cancel">
        {{ t('settings.page.cancel') }}
      </button>
      <span class="text-[12.5px] text-faint">{{ t('settings.page.unsavedChanges') }}</span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import SettingsFieldInput from './SettingsFieldInput.vue'
import { api } from '@/api/client'
import { useSettingsText } from '@/composables/useSettingsText'
import type { useSettingsForm } from '@/composables/useSettingsForm'
import type { NamingPreset, NamingPreview, NamingSchemes, SettingField, SettingSection } from '@/api/types'

const props = defineProps<{ section: SettingSection; form: ReturnType<typeof useSettingsForm> }>()

const { t, te } = useI18n()
const { sectionTitle, fieldLabel, fieldError } = useSettingsText()

// The four scheme fields, by their setting key and the preview's name.
const SCHEMES: { key: string; name: keyof NamingSchemes; folder: boolean }[] = [
  { key: 'media.naming.movie', name: 'movie', folder: false },
  { key: 'media.naming.episode', name: 'episode', folder: false },
  { key: 'media.naming.folderMovie', name: 'folderMovie', folder: true },
  { key: 'media.naming.folderEpisode', name: 'folderEpisode', folder: true },
]
const schemeKeys = new Set(SCHEMES.map((s) => s.key))

// The placeholders of backend/internal/naming/template.go; "optional" wraps
// the selection in [ ] (left out when a placeholder in it is empty).
const CHIPS: { id: string; text: string }[] = [
  { id: 'title', text: '{title}' },
  { id: 'year', text: '{year}' },
  { id: 'season', text: '{season:02}' },
  { id: 'episode', text: '{episode:02}' },
  { id: 'episodeTitle', text: '{episodeTitle}' },
  { id: 'channel', text: '{channel}' },
  { id: 'date', text: '{date}' },
  { id: 'tmdbId', text: '{tmdbId}' },
  { id: 'tvdbId', text: '{tvdbId}' },
  { id: 'tmdbTag', text: '{tmdbTag}' },
  { id: 'tvdbTag', text: '{tvdbTag}' },
  { id: 'optional', text: '[ … ]' },
  { id: 'folder', text: '/' },
]

// "/" only where it means something: a folder scheme.
const chips = computed(() => CHIPS.filter((c) => c.id !== 'folder' || SCHEMES.find((s) => s.key === active.value)?.folder))

const field = (key: string) => props.section.fields.find((f) => f.key === key) as SettingField
const otherFields = computed(() => props.section.fields.filter((f) => !f.hidden && !schemeKeys.has(f.key)))
const value = (key: string) => (props.form.drafts[key] as string | undefined) ?? ''
const schemes = computed<NamingSchemes>(() => Object.fromEntries(SCHEMES.map((s) => [s.name, value(s.key)])) as unknown as NamingSchemes)

const active = ref(SCHEMES[1].key)
const inputs = reactive<Record<string, HTMLInputElement | null>>({})

// A saved error (the backend refused Save) wins over the live one.
function errorOf(s: (typeof SCHEMES)[number]): string {
  const saved = props.form.errors[s.key]
  if (saved) return fieldError(saved)
  const live = preview.value?.errors[s.name]
  return live ? fieldError({ code: live }) : ''
}

function canReset(key: string): boolean {
  return value(key) !== ((field(key)?.default as string | undefined) ?? '')
}

async function insert(c: { id: string; text: string }) {
  const key = active.value
  const el = inputs[key]
  const cur = value(key)
  const start = el?.selectionStart ?? cur.length
  const end = el?.selectionEnd ?? cur.length
  const sel = cur.slice(start, end)
  const add = c.id === 'optional' ? `[${sel || ' '}]` : c.text
  props.form.setValue(key, cur.slice(0, start) + add + cur.slice(end))
  filled.value = false
  await nextTick()
  if (el) {
    el.focus()
    const caret = c.id === 'optional' && !sel ? start + 1 : start + add.length
    el.setSelectionRange(caret, c.id === 'optional' && !sel ? caret + 1 : caret)
  }
}

// Presets
const presets = computed<NamingPreset[]>(() => preview.value?.presets ?? [])
// Open for a scheme of one's own, a refused one, or once a person opened it.
const customToggled = ref<boolean | null>(null)
const customOpen = computed(() => customToggled.value ?? (!activePreset.value || SCHEMES.some((s) => Boolean(props.form.errors[s.key]))))
const activePreset = computed(() => presets.value.find((p) => SCHEMES.every((s) => p[s.name] === value(s.key)))?.id ?? '')
const filled = ref(false)
function presetName(id: string): string {
  return te(`settings.media.presetName.${id}`) ? t(`settings.media.presetName.${id}`) : id
}
function applyPreset(p: NamingPreset) {
  for (const s of SCHEMES) props.form.setValue(s.key, p[s.name])
  filled.value = true
}

// The live preview: the schemes as typed, a moment after the last key.
const preview = ref<NamingPreview | null>(null)
const failed = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
let seq = 0
async function load() {
  const n = ++seq
  try {
    const out = await api.media.namingPreview(schemes.value)
    if (n !== seq) return // a newer one is on its way
    preview.value = out
    failed.value = false
  } catch {
    if (n === seq) failed.value = true
  }
}
watch(schemes, () => {
  clearTimeout(timer)
  timer = setTimeout(load, 350)
})
onMounted(load)
onBeforeUnmount(() => clearTimeout(timer))

const saving = computed(() => props.form.savingSection.value === props.section.id)
async function save() {
  try {
    await props.form.saveSection(props.section)
    filled.value = false
  } catch {
    // field errors are shown inline
  }
}
function cancel() {
  props.form.cancelSection(props.section)
  filled.value = false
}
</script>
