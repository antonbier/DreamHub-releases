<!--
  The giving end of "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6), on
  Settings → System of the box: a paired DreamHub asked for this
  installation's backup. Shown only while a request waits. Its name and the
  address it asked from say whether it is the one the person expects; the
  preview lists, by name only, what would leave; confirming hands the file
  to that one request, once. Declining tells the asking DreamHub so.
-->
<template>
  <section v-if="request" class="rounded-sm border border-warn bg-tile p-5" aria-live="polite">
    <h2 class="text-[15.5px] font-semibold">{{ t('system.takeover.incoming.title') }}</h2>
    <p class="mt-1 text-[13px] text-text">
      {{ t('system.takeover.incoming.body', { hub: request.hub, address: request.address, time: formatTime(request.expiresAt) }) }}
    </p>
    <p class="mt-1 text-[13px] text-muted">{{ t('system.takeover.incoming.wants', { list: wants }) }}</p>
    <p class="mt-1 text-[12.5px] text-faint">
      {{ request.encrypted ? t('system.takeover.incoming.encrypted') : t('system.takeover.incoming.plain') }}
    </p>

    <p v-if="handed" class="mt-3 text-[12.5px] text-muted">{{ t('system.takeover.incoming.handed', { hub: request.hub }) }}</p>
    <div v-else-if="!plan" class="mt-3 flex flex-wrap gap-2">
      <button type="button" class="btn-secondary" :disabled="busy" @click="review">{{ t('system.takeover.incoming.review') }}</button>
      <button type="button" class="btn-secondary" :disabled="busy" @click="decline">{{ t('system.takeover.incoming.decline') }}</button>
    </div>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <div v-if="plan && leaving" class="mt-3">
      <PlanPreview
        :plan="plan"
        :confirm-label="t('system.takeover.incoming.confirm')"
        :busy="busy"
        :error="applyError"
        @confirm="apply"
        @cancel="plan = null"
      >
        {{ t('system.takeover.incoming.preview', { hub: leaving.to.hub, address: leaving.to.address }) }}
        <ul class="mt-2 flex flex-col gap-0.5 text-[12.5px] text-text">
          <li v-if="leaving.settings">{{ t('system.takeover.incoming.leaves.settings', { count: leaving.settings }, leaving.settings) }}</li>
          <li v-if="leaving.dashboard">{{ t('system.takeover.incoming.leaves.dashboard') }}</li>
          <li v-for="id in leaving.sections" :key="id">{{ sectionName(id) }}</li>
          <li v-if="leaving.secrets.length">{{ t('system.takeover.incoming.leaves.secrets', { names: listOf(leaving.secrets.map((k) => settingLabel(k, t, te))) }) }}</li>
          <li v-if="leaving.profiles.length">{{ t('system.takeover.incoming.leaves.profiles', { names: listOf(leaving.profiles) }) }}</li>
          <li v-if="leaving.library.length">{{ t('system.takeover.incoming.leaves.library', { names: listOf(leaving.library) }) }}</li>
          <li v-if="leaving.iptv.length">{{ t('system.takeover.incoming.leaves.iptv', { names: listOf(leaving.iptv.map((l) => l.name)) }) }}</li>
          <li v-if="leaving.ca">{{ t('system.takeover.incoming.leaves.ca') }}</li>
        </ul>
      </PlanPreview>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { settingLabel, takeoverLeaving } from '@/lib/backupRestore'
import { formatMoment } from '@/lib/format'
import type { IncomingTakeover, Plan } from '@/api/types'

const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()

const request = ref<IncomingTakeover | null>(null)
const plan = ref<Plan | null>(null)
const busy = ref(false)
const error = ref('')
const applyError = ref('')
const handed = ref(false)

const leaving = computed(() => (plan.value ? takeoverLeaving(plan.value) : null))

function formatTime(iso: string): string {
  return formatMoment(new Date(iso), 'time', locale.value, timeZone.value)
}

function listOf(names: string[]): string {
  return new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)
}

const wants = computed(() => {
  const r = request.value
  if (!r) return ''
  const parts = [t('system.takeover.incoming.wantsBase')]
  if (r.secrets) parts.push(t('system.takeover.incoming.wantsSecrets'))
  if (r.ca) parts.push(t('system.takeover.incoming.wantsCa'))
  return listOf(parts)
})

function sectionName(id: string): string {
  const key = `system.takeover.incoming.section.${id}`
  return te(key) ? t(key) : t('system.takeover.incoming.section.other', { name: id })
}

async function load() {
  try {
    request.value = (await api.system.takeoverIncoming()).request
    handed.value = request.value?.state === 'ready'
  } catch {
    request.value = null
  }
}

onMounted(load)

async function review() {
  if (!request.value) return
  busy.value = true
  error.value = ''
  applyError.value = ''
  try {
    plan.value = (await api.system.takeoverConfirmPlan(request.value.id)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function apply() {
  if (!plan.value) return
  busy.value = true
  applyError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    plan.value = null
    handed.value = true
  } catch (err) {
    applyError.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function decline() {
  if (!request.value) return
  busy.value = true
  error.value = ''
  try {
    await api.system.takeoverDecline(request.value.id)
    request.value = null
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>
