<!--
  One settings field, rendered from its schema (backend/internal/settings.Field).
  The control follows `field.type`; secret/password fields clear themselves
  on focus so typing always replaces rather than edits the masked
  placeholder — see the focus/blur handlers below.
-->
<template>
  <div class="grid grid-cols-[220px_1fr] items-start gap-4 below-md:grid-cols-1 below-md:gap-1.5">
    <label :for="inputId" class="pt-1.5 text-[14px] text-muted">{{ label }}</label>
    <div class="max-w-[420px]">
      <!-- bool -->
      <button
        v-if="field.type === 'bool'"
        :id="inputId"
        type="button"
        role="switch"
        :aria-checked="Boolean(modelValue)"
        class="flex h-6 w-10 items-center rounded-full border p-0.5 transition-colors"
        :class="modelValue ? 'border-accent bg-accent justify-end' : 'border-line bg-field justify-start'"
        @click="$emit('update:modelValue', !modelValue)"
      >
        <!-- Off: a bordered track and a grey knob, as in the setup assistant — a dark knob on a dark track was all but invisible. -->
        <span class="h-4.5 w-4.5 rounded-full shadow-sm" :class="modelValue ? 'bg-bg' : 'bg-muted'" />
      </button>

      <!-- enum -->
      <select
        v-else-if="field.type === 'enum'"
        :id="inputId"
        class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
        :value="modelValue"
        @change="$emit('update:modelValue', ($event.target as HTMLSelectElement).value)"
      >
        <option v-for="opt in field.options ?? []" :key="opt" :value="opt">{{ optionLabel(field, opt) }}</option>
      </select>

      <!-- int -->
      <input
        v-else-if="field.type === 'int'"
        :id="inputId"
        type="number"
        :min="field.min"
        :max="field.max"
        class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
        :value="modelValue as number | string"
        @input="onInt($event)"
      />

      <!-- secret / password: clear on focus if untouched, so typing always
           starts fresh rather than editing the masked text or a stale draft. -->
      <input
        v-else-if="field.type === 'secret' || field.type === 'password'"
        :id="inputId"
        type="password"
        autocomplete="new-password"
        :placeholder="secretPlaceholder"
        class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
        :value="(modelValue as string) ?? ''"
        @focus="onSecretFocus"
        @blur="onSecretBlur"
        @input="$emit('update:modelValue', ($event.target as HTMLInputElement).value)"
      />

      <!-- string / timezone -->
      <input
        v-else
        :id="inputId"
        type="text"
        :placeholder="field.type === 'timezone' ? 'Europe/Berlin' : undefined"
        :list="field.type === 'timezone' && zones.length ? `${inputId}-zones` : undefined"
        class="w-full rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
        :value="(modelValue as string) ?? ''"
        @input="$emit('update:modelValue', ($event.target as HTMLInputElement).value)"
      />
      <!-- The browser's own list of zones: typing narrows it, so nobody has to know the spelling. -->
      <datalist v-if="field.type === 'timezone' && zones.length" :id="`${inputId}-zones`">
        <option v-for="z in zones" :key="z" :value="z" />
      </datalist>

      <p v-if="field.type === 'timezone'" class="mt-1 text-[12.5px] text-faint">{{ t('settings.page.timezoneHint') }}</p>
      <p v-else-if="field.key === 'network.allowedHosts'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.allowedHostsHint') }}
      </p>
      <p v-else-if="field.key === 'mcp.enabled'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.mcpEnabledHint') }}
      </p>
      <p v-else-if="field.key === 'automation.runEnabled'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.runEnabledHint') }}
      </p>
      <p v-else-if="field.key === 'automation.pauseAll'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.pauseAllHint') }}
      </p>
      <p v-else-if="field.key === 'push.server'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.pushServerHint') }}
      </p>
      <p v-else-if="field.key === 'plex.url'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.plexUrlHint') }}
      </p>
      <p v-else-if="field.key === 'jellyfin.url'" class="mt-1 text-[12.5px] text-faint" data-test="jellyfin-url-hint">
        {{ t('settings.page.jellyfinUrlHint') }}
      </p>
      <p v-else-if="field.key === 'plex.fallbackUrls'" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.plexFallbackUrlsHint') }}
      </p>
      <p v-else-if="field.key.startsWith('media.naming.folder')" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.folderHint') }}
      </p>
      <p v-else-if="field.key.startsWith('media.naming.')" class="mt-1 text-[12.5px] text-faint">
        {{ t('settings.page.namingHint') }}
      </p>
      <p v-else-if="field.type === 'secret' || field.type === 'password'" class="mt-1 text-[12.5px] text-faint">
        {{ statusHint }}
      </p>

      <p v-if="genericHint" class="mt-1 text-[12.5px] text-faint">{{ genericHint }}</p>

      <p v-if="error" class="mt-1 text-[12.5px] text-warn">{{ errorText }}</p>

      <div class="mt-1 flex gap-3">
        <button
          v-if="canReset"
          type="button"
          class="text-[12.5px] text-accent hover:underline"
          :aria-label="`${resetLabel} – ${label}`"
          @click="$emit('reset')"
        >
          {{ resetLabel }}
        </button>
        <button
          v-if="field.type === 'password' && field.hasValue"
          type="button"
          class="text-[12.5px] text-accent hover:underline"
          :aria-label="`${t('settings.page.clear')} – ${label}`"
          @click="$emit('reset')"
        >
          {{ t('settings.page.clear') }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useSettingsText } from '@/composables/useSettingsText'
import type { FieldError, SettingField } from '@/api/types'

const props = defineProps<{
  field: SettingField
  modelValue: unknown
  // The pristine (last-loaded) value — restored on an empty blur so a mere
  // focus-then-click-away on a secret/password field never counts as a
  // change. See onSecretBlur.
  original: unknown
  error?: FieldError
}>()
const emit = defineEmits<{ 'update:modelValue': [unknown]; reset: [] }>()

const { t, te } = useI18n()
const { fieldLabel, optionLabel, fieldError } = useSettingsText()

const inputId = `setting-${props.field.key}`
// A field's own short explanation sits next to its label key ("…Hint"), so the
// label stays one short line instead of a sentence squeezed into the label column.
const genericHint = computed(() => (te(`${props.field.label}Hint`) ? t(`${props.field.label}Hint`) : ''))
const zones: string[] = (() => {
  try {
    return (Intl as unknown as { supportedValuesOf?: (k: string) => string[] }).supportedValuesOf?.('timeZone') ?? []
  } catch {
    return []
  }
})()
const label = computed(() => fieldLabel(props.field))
const errorText = computed(() => (props.error ? fieldError(props.error) : ''))
// A field with no default has nothing to "reset to": it is cleared (R4-2-06).
const noDefault = computed(() => props.field.default === undefined || props.field.default === null || props.field.default === '')
const resetLabel = computed(() =>
  props.field.type === 'secret' || noDefault.value ? t('settings.page.clear') : t('settings.page.resetField'),
)
// Only offered when there is something to go back to: the value on screen
// differs from the default (a secret is cleared instead).
const canReset = computed(() => {
  // A switch is its own way back; a reset link under it is noise.
  if (props.field.type === 'password' || props.field.type === 'bool') return false
  if (props.field.type === 'secret') return !props.field.isDefault
  const same = (v: unknown) => (v === undefined || v === null ? '' : v)
  return same(props.modelValue) !== same(props.field.default)
})
const secretPlaceholder = computed(() =>
  // The box's password is a secret DreamHub sends on (not a hash), but still a password, not a key.
  props.field.type === 'password' || props.field.key.endsWith('.password') ? t('settings.page.passwordPlaceholder') : t('settings.page.secretPlaceholder'),
)
const statusHint = computed(() => (props.field.hasValue ? t('settings.page.isSet') : t('settings.page.notSet')))

// If the field is still exactly what it was on load (pristine — whether
// that's a masked secret, or nothing at all), clicking in clears it so the
// user always types a fresh value rather than appending to a mask or a
// leftover draft. Clicking away again without typing restores that
// pristine state instead of accidentally clearing a real secret.
function onSecretFocus(e: FocusEvent) {
  const input = e.target as HTMLInputElement
  if (input.value !== '') {
    input.value = ''
    emit('update:modelValue', '')
  }
}
// An emptied number box stays empty (the server asks for a value) instead of
// snapping to 0, which would also be saved as a real limit.
function onInt(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  emit('update:modelValue', raw === '' ? '' : Number(raw))
}
function onSecretBlur(e: FocusEvent) {
  const input = e.target as HTMLInputElement
  if (input.value === '') {
    emit('update:modelValue', props.original)
  }
}
</script>
