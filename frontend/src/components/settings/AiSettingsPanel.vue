<!--
  The AI settings tab (docs/archive/assistant/UX_PLAN.md, U1; artboard
  docs/design/ki-zentrale/EinstellungenKI.dc.html): one provider for
  Recommendations, the Assistant and the name suggestions, set up in three
  steps. Drives the "ai" schema section through the page's settings form, so
  drafts, validation errors and the unsaved-changes guard work like every
  other section. Only the fields of the chosen provider are shown; the rest
  keeps its stored value.
-->
<template>
  <section class="flex flex-col gap-4">
    <p class="text-[13.5px] text-muted">{{ t('settings.aiTab.intro') }}</p>

    <!-- 1 Provider -->
    <div class="rounded-sm border border-line bg-tile p-5">
      <h2 class="mb-1 text-[15.5px] font-semibold">{{ t('settings.aiTab.step1') }}</h2>
      <fieldset>
        <legend class="sr-only">{{ t('settings.aiTab.step1') }}</legend>
        <div class="mt-2 grid grid-cols-3 gap-3 below-md:grid-cols-1">
          <label
            v-for="p in PROVIDERS"
            :key="p"
            class="flex cursor-pointer flex-col gap-1 rounded-sm border p-3 has-focus-visible:outline-2 has-focus-visible:outline-accent"
            :class="provider === p ? 'border-accent bg-field' : 'border-line'"
          >
            <span class="flex items-center gap-2 text-[14px] font-semibold">
              <input type="radio" name="ai-provider" :value="p" :checked="provider === p" class="accent-[var(--color-accent)]" @change="form.setValue('ai.chat.provider', p)" />
              {{ t(`settings.aiTab.provider.${p}.name`) }}
            </span>
            <span class="ps-6 text-[12.5px] text-muted">{{ t(`settings.aiTab.provider.${p}.text`) }}</span>
          </label>
        </div>
      </fieldset>
    </div>

    <!-- 2 Access, only the chosen provider's fields -->
    <div class="rounded-sm border border-line bg-tile p-5">
      <h2 class="mb-1 text-[15.5px] font-semibold">{{ t('settings.aiTab.step2', { provider: t(`settings.aiTab.provider.${provider}.name`) }) }}</h2>
      <p class="mb-4 text-[13px] text-muted">{{ t(`settings.aiTab.access.${provider}`) }}</p>
      <div class="flex flex-col gap-4">
        <template v-if="provider === 'openai'">
          <SettingsFieldInput v-bind="bind('ai.openai.apiKey')" />
          <SettingsFieldInput v-bind="bind('ai.chat.model')" />
        </template>
        <template v-else-if="provider === 'claude'">
          <SettingsFieldInput v-bind="bind('ai.claude.apiKey')" />
          <SettingsFieldInput v-bind="bind('ai.chat.model')" />
        </template>
        <template v-else>
          <SettingsFieldInput v-bind="bind('ai.chat.baseUrl')" />
          <SettingsFieldInput v-bind="bind('ai.chat.model')" />
          <SettingsFieldInput v-bind="bind('ai.openai.apiKey', 'settings.aiTab.optionalKey')" />
        </template>
        <p class="text-[12.5px] text-faint">{{ t(provider === 'compatible' ? 'settings.aiTab.modelHintRequired' : 'settings.aiTab.modelHint') }}</p>
      </div>
      <div class="mt-4 flex flex-wrap items-center gap-3">
        <button type="button" class="btn-secondary" data-test="ai-test" :disabled="busy" @click="testConnection">
          {{ testing ? t('settings.aiTab.testing') : dirty ? t('settings.aiTab.saveAndTest') : t('settings.aiTab.test') }}
        </button>
        <p v-if="dirty && !testing" class="text-[12.5px] text-faint">{{ t('settings.aiTab.saveAndTestHint') }}</p>
        <p role="status" aria-live="polite" class="text-[13px]" :class="result?.ok ? 'text-ok' : 'text-warn'">
          <template v-if="result">{{ t(`settings.aiTab.result.${result.code}`) }}</template>
        </p>
      </div>
    </div>

    <!-- 3 Budget and use -->
    <div class="rounded-sm border border-line bg-tile p-5">
      <h2 class="mb-3 text-[15.5px] font-semibold">{{ t('settings.aiTab.step3') }}</h2>
      <div class="flex flex-col gap-4">
        <SettingsFieldInput v-bind="bind('ai.dailyTokens')" />
        <div v-if="status" class="max-w-[656px] ps-[236px] below-md:ps-0">
          <div class="h-1.5 overflow-hidden rounded-full bg-field" aria-hidden="true">
            <div class="h-full bg-accent" :style="{ inlineSize: `${Math.min(100, percent)}%` }" />
          </div>
          <p class="mt-1 text-[12.5px] text-muted">
            {{ t('settings.aiTab.usage', { used: num(status.usedToday), limit: num(status.dailyTokens), percent }) }}
          </p>
          <p class="text-[12.5px] text-faint">{{ t('settings.aiTab.usageHint') }}</p>
        </div>
        <div class="grid grid-cols-[220px_1fr] gap-4 below-md:grid-cols-1 below-md:gap-1.5">
          <span class="text-[14px] text-muted">{{ t('settings.aiTab.usedFor') }}</span>
          <ul class="list-disc ps-5 text-[13.5px]">
            <li>{{ t('settings.aiTab.use.recommendations') }}</li>
            <li>{{ t('settings.aiTab.use.assistant') }}</li>
            <li>{{ t('settings.aiTab.use.names') }}</li>
          </ul>
        </div>
        <div v-if="can('profiles')" class="grid grid-cols-[220px_1fr] gap-4 below-md:grid-cols-1 below-md:gap-1.5">
          <span class="text-[14px] text-muted">{{ t('settings.aiTab.whoMayAsk') }}</span>
          <p class="text-[13.5px]">
            {{ t('settings.aiTab.whoMayAskText') }}
            <RouterLink to="/settings/profiles" class="text-accent underline">{{ t('settings.aiTab.openProfiles') }}</RouterLink>
          </p>
        </div>
      </div>
    </div>

    <!-- Advanced -->
    <details class="rounded-sm border border-line bg-tile p-5">
      <summary class="cursor-pointer text-[15.5px] font-semibold">{{ t('settings.aiTab.advanced') }}</summary>
      <p class="mb-4 mt-1 text-[13px] text-muted">{{ t('settings.aiTab.advancedText') }}</p>
      <div class="flex flex-col gap-4">
        <SettingsFieldInput v-bind="bind('ai.agent.questionTokens')" />
        <SettingsFieldInput v-bind="bind('ai.agent.allowed')" />
        <p class="text-[12.5px] text-faint">{{ t('settings.aiTab.allowedHint') }}</p>
      </div>
    </details>

    <div v-if="form.sectionDirty(section)" class="flex items-center gap-3">
      <button type="button" class="btn-primary" :disabled="busy" @click="save">
        {{ form.savingSection.value === section.id ? t('settings.page.saving') : t('settings.page.save') }}
      </button>
      <button type="button" class="text-[13px] text-muted hover:text-text" :disabled="busy" @click="form.cancelSection(section)">
        {{ t('settings.page.cancel') }}
      </button>
      <span class="text-[12.5px] text-faint">{{ t('settings.page.unsavedChanges') }}</span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import SettingsFieldInput from './SettingsFieldInput.vue'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import type { useSettingsForm } from '@/composables/useSettingsForm'
import type { AiStatus, AiTestResult, SettingSection } from '@/api/types'

const props = defineProps<{ section: SettingSection; form: ReturnType<typeof useSettingsForm> }>()

const PROVIDERS = ['openai', 'claude', 'compatible'] as const
type Provider = (typeof PROVIDERS)[number]

const { t, locale } = useI18n()
const { can } = useAuth()

const provider = computed<Provider>(() => {
  const v = props.form.drafts['ai.chat.provider']
  return PROVIDERS.includes(v as Provider) ? (v as Provider) : 'openai'
})

// A field of the section as SettingsFieldInput wants it. `label` swaps the
// text where the same field means something else for another provider.
function bind(key: string, label?: string) {
  const field = props.section.fields.find((f) => f.key === key)!
  return {
    field: label ? { ...field, label } : field,
    modelValue: props.form.drafts[key],
    original: field.type === 'password' ? undefined : field.value,
    error: props.form.errors[key],
    'onUpdate:modelValue': (v: unknown) => props.form.setValue(key, v),
    onReset: () => props.form.resetField(key),
  }
}

const num = (n: number) => new Intl.NumberFormat(locale.value).format(n)

const status = ref<AiStatus | null>(null)
const percent = computed(() => (status.value && status.value.dailyTokens > 0 ? Math.round((status.value.usedToday / status.value.dailyTokens) * 100) : 0))
async function loadStatus() {
  try {
    status.value = await api.ai.status()
  } catch {
    status.value = null // the page still works without the usage line
  }
}

const saving = computed(() => props.form.savingSection.value === props.section.id)
const testing = ref(false)
const busy = computed(() => saving.value || testing.value)
const result = ref<AiTestResult | null>(null)
const dirty = computed(() => props.form.sectionDirty(props.section))

// An answer belongs to the settings it was got with: when a field changes it
// no longer describes what is on the screen. A model name belongs to its
// provider, so a switch gives the model field back its default instead of
// carrying "gpt-4o-mini" over to Claude.
watch(
  () => [provider.value, props.form.drafts['ai.chat.model'], props.form.drafts['ai.chat.baseUrl'], props.form.drafts['ai.openai.apiKey'], props.form.drafts['ai.claude.apiKey']],
  () => {
    result.value = null
  },
)
watch(provider, () => {
  if (props.form.drafts['ai.chat.model']) props.form.resetField('ai.chat.model')
})

async function save(): Promise<boolean> {
  try {
    await props.form.saveSection(props.section)
    result.value = null
    void loadStatus()
    return true
  } catch {
    return false // field errors are shown inline
  }
}

// "Test connection" tests what is saved, so unsaved changes are saved first;
// the button says so ("Save and test") instead of saving silently.
async function testConnection() {
  testing.value = true
  try {
    if (props.form.sectionDirty(props.section) && !(await save())) return
    result.value = await api.ai.test()
    void loadStatus()
  } catch {
    result.value = { ok: false, code: 'unreachable' }
  } finally {
    testing.value = false
  }
}

onMounted(loadStatus)
</script>
