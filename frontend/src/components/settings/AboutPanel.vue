<!--
  Settings → System → "About DreamHub": the running version and, for an
  admin, DreamHub's own update (backend internal/selfupdate) — whether a
  newer version is out (from the DreamHub feed, else the GitHub release), what
  is new, and the update itself as a preview to confirm. DreamHub restarts
  during the update; the card waits for it to come back with the new version
  and reloads the page.
-->
<template>
  <section class="rounded-sm border border-line bg-tile p-5" data-test="about">
    <h2 data-fold-title class="text-[15.5px] font-semibold">{{ t('system.about.title') }}</h2>
    <dl class="mt-2 grid grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-[13px] below-sm:grid-cols-1 below-sm:gap-y-0">
      <dt class="text-muted below-sm:mt-1.5">{{ t('system.about.version', { version }) }}</dt>
      <dd class="min-w-0 wrap-break-word text-text">{{ t('system.about.copyright') }}</dd>
    </dl>

    <div v-if="state" class="mt-3 border-t border-line-soft pt-3 text-[13px]" data-test="self-update">
      <!-- Restarting: wait for the new version. -->
      <p v-if="phase === 'restarting'" class="flex items-center gap-2 text-text" role="status">
        <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-accent" />{{ t('system.update.restarting', { version: target }) }}
      </p>
      <p v-else-if="phase === 'done'" class="flex items-center gap-1.5 text-ok" role="status">
        <span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('system.update.done', { version: target }) }}
      </p>
      <template v-else>
        <div v-if="doneRun" class="text-text" role="status" data-test="updated">
          <p class="flex items-center gap-1.5 text-ok"><span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ t('system.update.updated', { from: doneRun.from, to: doneRun.to }) }}</p>
          <p v-if="doneRun.pluginChanged" class="mt-1 text-[12.5px] text-muted">{{ t('system.update.pluginChanged') }}</p>
        </div>
        <p v-if="failedRun" class="text-warn" role="alert">{{ t('system.update.failed', { version: failedRun.to }) }}</p>
        <pre v-if="failedRun?.output" class="mt-1 max-h-40 overflow-auto whitespace-pre-wrap wrap-break-word rounded-sm bg-bg p-2 font-mono text-[12px] text-muted">{{ failedRun.output }}</pre>
        <p v-if="phase === 'timeout'" class="text-warn" role="alert">{{ t('system.update.timeout') }}</p>

        <template v-if="state.latest">
          <p class="text-text">
            <span class="font-semibold">{{ t('system.update.available', { version: state.latest.version }) }}</span>
            <a :href="state.latest.page" target="_blank" rel="noopener" class="ms-2 text-accent hover:underline">{{ t('system.update.releasePage') }}</a>
          </p>
          <details v-if="state.latest.notes" class="mt-2 rounded-sm border border-line-soft bg-bg p-3" :open="!!plan" data-test="notes">
            <summary class="cursor-pointer text-[13px] font-semibold text-text">{{ t('system.update.whatsNew') }}</summary>
            <p class="mt-1 text-[12px] text-faint">{{ t('system.update.notesEnglish') }}</p>
            <div class="mt-2 max-h-80 overflow-auto"><HelpBody :markdown="state.latest.notes" /></div>
          </details>
          <PlanPreview
            v-if="plan"
            class="mt-2"
            :plan="plan"
            :confirm-label="t('system.update.confirm')"
            :busy="applying"
            :error="planError"
            @confirm="apply"
            @cancel="plan = null"
          >
            <p>{{ t('system.update.preview', { from: state.current, to: state.latest.version }) }}</p>
            <!-- R3-5-02: Backup & restore is on this same tab, above. -->
            <p class="mt-1 text-[12.5px] text-muted" data-test="backup-first">{{ t('updates.backupFirst', { where: t('system.backup.title') }) }}</p>
          </PlanPreview>
          <p v-else-if="state.container" class="mt-1 text-[12.5px] text-muted" data-test="container-update">{{ t('system.update.container') }}</p>
          <div v-else-if="state.available" class="mt-2 flex flex-wrap items-center gap-3">
            <button
              type="button"
              class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60"
              :disabled="previewing"
              @click="preview"
            >
              {{ t('system.update.install') }}
            </button>
            <p v-if="planError" class="text-[12.5px] text-warn">{{ planError }}</p>
          </div>
          <p v-else class="mt-1 text-[12.5px] text-faint">{{ t('system.update.readOnly') }}</p>
        </template>
        <p v-else-if="!state.error && state.checkedAt" class="text-muted">{{ t('system.update.upToDate') }}</p>

        <p v-if="state.error" class="mt-1 text-[12.5px] text-warn">{{ t('system.update.checkFailed') }}</p>
        <div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[12.5px] text-faint">
          <span v-if="state.checkedAt">{{ t('system.update.checkedAt', { time: checkedAt }) }}</span>
          <button v-if="!plan" type="button" class="text-accent hover:underline disabled:opacity-60" :disabled="checking" @click="load(true)">
            {{ checking ? t('system.update.checking') : t('system.update.checkNow') }}
          </button>
        </div>
      </template>
    </div>

    <a
      href="https://github.com/antonbier/DreamHub-releases"
      target="_blank"
      rel="noopener"
      class="mt-3 inline-block text-[13.5px] text-accent hover:underline"
    >
      {{ t('system.about.repo') }}
    </a>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import HelpBody from '@/components/help/HelpBody.vue'
import { useAuth } from '@/composables/useAuth'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { formatMoment } from '@/lib/format'
import type { Plan, SelfUpdateView } from '@/api/types'

const { t, locale } = useI18n()
const { can } = useAuth()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()

const version = ref('')
const state = ref<SelfUpdateView | null>(null)
const checking = ref(false)
const previewing = ref(false)
const applying = ref(false)
const plan = ref<Plan | null>(null)
const planError = ref('')
const target = ref('')
// idle → restarting (waiting for the new version) → done (reloading), or
// timeout when it does not come back with it.
const phase = ref<'idle' | 'restarting' | 'done' | 'timeout'>('idle')

const checkedAt = computed(() => (state.value?.checkedAt ? formatMoment(new Date(state.value.checkedAt), 'dateTimeShort', locale.value, timeZone.value) : ''))
// A run that brought the running version, in the last day: say so once the
// page is back, with the TV plugin note when the plugin changed.
const doneRun = computed(() => {
  const run = state.value?.run
  if (!run || !run.finished || !run.ok || run.to !== state.value?.current) return null
  return Date.now() - new Date(run.startedAt).getTime() < 24 * 3600 * 1000 ? run : null
})
// A run that ended badly — only while it is still the newest news (the
// version it aimed for is not running).
const failedRun = computed(() => {
  const run = state.value?.run
  return run && run.finished && !run.ok && run.to !== state.value?.current ? run : null
})

async function load(check = false) {
  try {
    version.value = (await api.health()).version
  } catch {
    /* the version stays empty */
  }
  if (!can('system')) return
  checking.value = check
  try {
    state.value = await api.admin.selfUpdate(check)
  } catch {
    // Older backends and errors: the card shows the version only.
  } finally {
    checking.value = false
  }
}

async function preview() {
  previewing.value = true
  planError.value = ''
  try {
    plan.value = (await api.admin.selfUpdatePlan()).plan
  } catch (err) {
    planError.value = planErrorMessage(err)
  } finally {
    previewing.value = false
  }
}

const POLL_MS = 3000
const GIVE_UP_MS = 10 * 60 * 1000
let poll: number | undefined

async function apply() {
  if (!plan.value || !state.value?.latest) return
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
  } catch (err) {
    planError.value = planErrorMessage(err)
    applying.value = false
    plan.value = null
    return
  }
  target.value = state.value.latest.version
  plan.value = null
  applying.value = false
  phase.value = 'restarting'
  const started = Date.now()
  const tick = async () => {
    try {
      const v = (await api.health()).version
      if (v === target.value) {
        phase.value = 'done'
        window.setTimeout(() => window.location.reload(), 1500)
        return
      }
      // Still the old version: has the install given up?
      const s = await api.admin.selfUpdate()
      if (s.run?.finished && !s.run.ok) {
        state.value = s
        phase.value = 'idle'
        return
      }
    } catch {
      /* DreamHub is restarting */
    }
    if (Date.now() - started > GIVE_UP_MS) {
      phase.value = 'timeout'
      return
    }
    poll = window.setTimeout(tick, POLL_MS)
  }
  poll = window.setTimeout(tick, POLL_MS)
}

onMounted(() => void load())
onBeforeUnmount(() => window.clearTimeout(poll))
</script>
