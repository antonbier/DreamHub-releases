<!--
  Lock or unlock one or many channels with the box's parental control
  (docs/PLAN_CHANNEL_LIST.md, B10). Nothing is written before the preview is
  confirmed. The box's PIN is typed here for this one change: it goes to the
  backend with the request, is not kept anywhere in the browser (the field is
  emptied as soon as it is sent) and is never stored by DreamHub. A box whose
  parental control is not set up gets a pointer to its own
  TV menu instead; DreamHub never sets a PIN.
-->
<template>
  <div class="mt-3 rounded-sm border border-line bg-tile p-3 text-[13.5px]" role="group" :aria-label="title" data-test="lock-sheet">
    <h3 class="font-semibold text-text">{{ title }}</h3>
    <p v-if="status === 'loading'" class="mt-2 text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="status === 'failed'" class="mt-2 text-muted"><ErrorText /></p>
    <p v-else-if="status === 'unset'" class="mt-2 text-text" data-test="lock-unset">{{ t('channels.lockSheet.unset') }}</p>
    <p v-else-if="status === 'unknown'" class="mt-2 text-text" data-test="lock-unknown">{{ t('channels.lockSheet.unknown') }}</p>
    <template v-else>
      <PlanPreview v-if="plan" class="mt-2" :plan="plan" :confirm-label="t(`channels.lockSheet.confirm.${lock ? 'lock' : 'unlock'}`)" :busy="busy" :error="error" @confirm="apply" @cancel="plan = null">
        <p v-for="(c, n) in plan.changes" :key="n">{{ t(`channels.lockSheet.line.${lock ? 'lock' : 'unlock'}`, { name: nameOf(c) }) }}</p>
      </PlanPreview>
      <form v-else class="mt-2 flex flex-wrap items-end gap-2" @submit.prevent="review">
        <label class="flex flex-col gap-0.5">
          <span class="text-faint">{{ t('channels.lockSheet.pin') }}</span>
          <input v-model="pin" type="password" autocomplete="off" inputmode="numeric" maxlength="32" class="w-32 rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="lock-pin" />
        </label>
        <button type="submit" class="btn-primary" :disabled="!pin || busy" data-test="lock-review">{{ busy ? t('common.loading') : t('channels.lockSheet.review') }}</button>
        <p class="w-full text-faint">{{ t('channels.lockSheet.pinNote') }}</p>
        <p v-if="error" class="w-full text-warn" role="alert">{{ error }}</p>
      </form>
    </template>
    <div v-if="!plan" class="mt-2 flex justify-end">
      <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="emit('close')">{{ t('channels.lockSheet.close') }}</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import ErrorText from '@/components/ErrorText.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import type { ChannelChange, Plan, PlanChange } from '@/api/types'

const props = defineProps<{ items: { ref: string; name: string }[]; lock: boolean }>()
const emit = defineEmits<{ close: []; done: [lock: boolean] }>()
const { t } = useI18n()
const { planErrorMessage } = usePlanError()

const status = ref<'loading' | 'failed' | 'unset' | 'unknown' | 'ready'>('loading')
const pin = ref('')
const plan = ref<Plan | null>(null)
const busy = ref(false)
const error = ref('')
const title = computed(() => t(`channels.lockSheet.title.${props.lock ? 'lock' : 'unlock'}`, { n: props.items.length }, props.items.length))
const nameOf = (c: PlanChange) => ((c.after ?? c.before ?? {}) as ChannelChange).name ?? ''

onMounted(async () => {
  try {
    const a = await api.channels.access()
    status.value = !a.parentalConfigured ? 'unset' : !a.lockKnown ? 'unknown' : 'ready'
  } catch {
    status.value = 'failed'
  }
})

async function review() {
  busy.value = true
  error.value = ''
  const typed = pin.value
  pin.value = '' // gone from the page as soon as it is sent
  try {
    plan.value = (await api.channels.planLock(props.items.map((i) => i.ref), props.lock, typed)).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function apply() {
  if (!plan.value) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(plan.value.id)
    emit('done', props.lock)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>
