<!--
  Settings → Library → Jellyseerr: "Test connection" (docs/PLAN_LIBRARY_UX3.md,
  V4). It tests what is saved, so unsaved changes are saved first and the
  button says so ("Save and test"). The answer is a code, never the manager's
  own text.
-->
<template>
  <div class="mt-4 flex flex-wrap items-center gap-3" data-testid="seerr-test">
    <button type="button" class="btn-secondary" data-testid="seerr-test-button" :disabled="busy" @click="run">
      {{ testing ? t('settings.jellyseerr.testing') : dirty ? t('settings.jellyseerr.saveAndTest') : t('settings.jellyseerr.test') }}
    </button>
    <p v-if="!result" class="text-[12.5px] text-faint">{{ t('settings.jellyseerr.testHint') }}</p>
    <p v-else role="status" aria-live="polite" class="text-[13px]" :class="result.ok ? 'text-ok' : 'text-warn'" data-testid="seerr-test-result">
      {{ message }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import type { SettingSection } from '@/api/types'
import type { useSettingsForm } from '@/composables/useSettingsForm'

const props = defineProps<{
  section: SettingSection
  form: ReturnType<typeof useSettingsForm>
  dirty: boolean
}>()
const emit = defineEmits<{ tested: [] }>()
const { t } = useI18n()

type Result = Awaited<ReturnType<typeof api.library.requestTest>>
const testing = ref(false)
const result = ref<Result | null>(null)
const busy = computed(() => testing.value || props.form.savingSection.value === props.section.id)
const message = computed(() => {
  const r = result.value
  if (!r) return ''
  if (r.ok) return r.version ? t('settings.jellyseerr.result.ok', { version: r.version }) : t('settings.jellyseerr.result.okNoVersion')
  return t(`settings.jellyseerr.result.${r.code}`)
})

// An answer belongs to the settings it was got with.
watch(
  () => [props.form.drafts['jellyseerr.url'], props.form.drafts['jellyseerr.apiKey']],
  () => {
    result.value = null
  },
)

async function run() {
  testing.value = true
  try {
    if (props.dirty) {
      try {
        await props.form.saveSection(props.section)
      } catch {
        return // field errors are shown inline
      }
    }
    result.value = await api.library.requestTest()
    emit('tested')
  } catch {
    result.value = { ok: false, code: 'unreachable' }
  } finally {
    testing.value = false
  }
}
</script>
