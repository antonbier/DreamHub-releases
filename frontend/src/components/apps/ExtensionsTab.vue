<!--
  The "Extensions" tab (docs/archive/EXTENSIONHUB_PLAN.md, E1, #46 —
  unchanged by the AppsHub rename, docs/APPSHUB_PLAN.md, App1): one card
  per registered extension — installing five extensions grows the
  navigation by zero entries, not five. Each card is a handful of
  status/meter/list/action widgets an extension's own separate process
  describes as plain data (backend/internal/extension); this is the one
  generic renderer for all of them, so an extension never ships frontend
  code. An action widget's button goes through the same preview-and-confirm
  flow (PlanPreview) every built-in hub's own actions do — but since an
  extension owns no i18n key in DreamHub's own locale files, its preview
  text is the plan's own `summary` field, shown verbatim rather than
  translated (contrast every other hub's panel, which builds its preview
  text from a local i18n key).
-->
<template>
  <div>
    <TabIntro :text="t('apps.intro.extensions')" />
    <!-- Where they come from: an extension is a package like any other. -->
    <p class="mt-2 text-[13px] text-muted">
      {{ t('extensions.howToInstall') }}
      <button type="button" class="text-accent hover:underline" @click="emit('packages')">{{ t('extensions.howToInstallLink') }}</button>
    </p>
    <p v-if="loading" class="mt-4 text-[13px] text-faint">{{ t('common.loading') }}</p>
    <p v-else-if="error" class="mt-4 text-[13px] text-faint">{{ error }}</p>
    <p v-else-if="cards.length === 0" class="mt-4 text-[13px] text-faint">{{ t('extensions.empty') }}</p>

    <div v-else class="mt-5 flex flex-col gap-4">
      <section v-for="card in cards" :key="card.id" class="rounded-sm border border-line bg-tile p-4">
        <div class="flex items-center gap-2">
          <Icon :name="card.icon || 'extension'" :size="18" class="text-muted" />
          <h2 class="text-[14px] font-semibold text-text">{{ card.name }}</h2>
          <span v-if="card.declarative" class="rounded-sm bg-tile-2 px-1.5 py-0.5 text-[11.5px] text-muted">{{ t('extensions.widgets.declarative') }}</span>
          <span v-if="card.status !== 'available'" class="h-1.5 w-1.5 rounded-full" :class="card.status === 'degraded' ? 'bg-warn' : 'bg-faint'" />
          <button
            v-if="card.settings"
            type="button"
            class="ms-auto rounded-sm px-2 py-1 text-[12.5px] text-accent hover:bg-tile-2"
            :aria-expanded="settingsOpen === card.id"
            @click="settingsOpen = settingsOpen === card.id ? null : card.id"
          >
            {{ t('extensions.settings.open') }}
          </button>
        </div>
        <ExtensionSettings v-if="settingsOpen === card.id" :id="card.id" @close="settingsOpen = null" />

        <ul v-if="card.problems.length > 0" class="mt-1.5 flex flex-col gap-1 text-[12.5px] text-muted">
          <li v-for="(p, i) in card.problems" :key="i">
            {{ describe(p) }}
            <span v-if="describeFix(p)" class="text-faint">{{ ' — ' + describeFix(p) }}</span>
          </li>
        </ul>

        <p v-if="card.paused" class="mt-1.5 text-[12.5px] text-muted">{{ t('extensions.widgets.paused') }}</p>
        <ExtensionWidgets
          v-if="card.widgets.length > 0"
          class="mt-3"
          :widgets="card.widgets"
          :columns="card.columns"
          :busy="!!pending"
          :time-zone="timeZone"
          @press="(actionId) => preview(card.id, actionId)"
        />
        <div v-if="pending?.cardId === card.id" class="mt-2">
          <p v-if="pending.done" class="flex items-center gap-1.5 text-[13px] text-ok" role="status">
            <span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('extensions.done') }}
          </p>
          <PlanPreview
            v-else-if="pending.plan"
            :plan="pending.plan"
            :confirm-label="t('extensions.confirm')"
            :busy="pending.applying"
            :error="pending.error"
            @confirm="apply"
            @cancel="pending = null"
          >
            {{ pending.plan.summary }}
            <ExtensionPlanDetails v-if="pending.plan.changes.length > 0" class="mt-2" :changes="pending.plan.changes" />
          </PlanPreview>
          <p v-else-if="pending.error" class="text-[12.5px] text-warn">{{ pending.error }}</p>
        </div>
      </section>
    </div>
    <DeclarativeExtensions v-if="can('extensions.manage')" @changed="load" />
  </div>
</template>

<script setup lang="ts">
import TabIntro from '@/components/apps/TabIntro.vue'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import DeclarativeExtensions from '@/components/apps/DeclarativeExtensions.vue'
import ExtensionPlanDetails from '@/components/extensions/ExtensionPlanDetails.vue'
import ExtensionSettings from '@/components/apps/ExtensionSettings.vue'
import ExtensionWidgets from '@/components/extensions/ExtensionWidgets.vue'
import { useAuth } from '@/composables/useAuth'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useProblem } from '@/composables/useProblem'
import { usePlanError } from '@/composables/usePlanError'
import type { ExtensionCard, Plan } from '@/api/types'

const emit = defineEmits<{ packages: [] }>()
const { t } = useI18n()
const { describe, describeFix } = useProblem()
const { friendly } = useFriendlyError()
const { planErrorMessage } = usePlanError()
const { timeZone } = useDisplayTimeZone()
const { can } = useAuth()

const cards = ref<ExtensionCard[]>([])
const settingsOpen = ref<string | null>(null)
const loading = ref(true)
const error = ref('')

async function load() {
  try {
    cards.value = (await api.extensions.list()).extensions
    error.value = ''
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    loading.value = false
  }
}

type Pending = { cardId: string; actionId: string; plan?: Plan; applying?: boolean; done?: boolean; error?: string }
const pending = ref<Pending | null>(null)

async function preview(cardId: string, actionId: string) {
  pending.value = { cardId, actionId }
  try {
    const res = await api.extensions.planAction(cardId, actionId)
    if (pending.value?.cardId === cardId && pending.value.actionId === actionId) {
      pending.value = { cardId, actionId, plan: res.plan }
    }
  } catch (err) {
    if (pending.value?.cardId === cardId && pending.value.actionId === actionId) {
      pending.value = { cardId, actionId, error: planErrorMessage(err) }
    }
  }
}

async function apply() {
  const p = pending.value
  if (!p?.plan) return
  pending.value = { ...p, applying: true, error: undefined }
  try {
    await api.plans.apply(p.plan.id)
    pending.value = { cardId: p.cardId, actionId: p.actionId, done: true }
    window.setTimeout(load, 500)
    window.setTimeout(() => {
      if (pending.value?.done) pending.value = null
    }, 4000)
  } catch (err) {
    pending.value = { cardId: p.cardId, actionId: p.actionId, error: planErrorMessage(err) }
  }
}

// Declarative extensions poll their devices only while someone looks (the
// list call is the lease): ask again every 30 s while the tab is visible.
let timer = 0
onMounted(() => {
  void load()
  timer = window.setInterval(() => {
    if (!document.hidden && cards.value.some((c) => c.declarative) && !pending.value) void load()
  }, 30_000)
})
onBeforeUnmount(() => window.clearInterval(timer))
</script>
