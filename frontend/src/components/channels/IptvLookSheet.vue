<!--
  "Let the assistant look" (docs/IPTV_REWORK.md, K1): the side sheet behind the
  selection bar. For the ticked internet channels it shows what DreamHub found
  — is there a programme (✓ / ✗), which satellite channel's guide the channel
  could show (a twin), which picon the online collection has — with the best
  suggestion already chosen in each list. Nothing is saved by looking. "Preview"
  turns the choices into ONE plan; only its confirmation saves them. The twins
  and picons are DreamHub's own notes: no bouquet and nothing on the box changes.
-->
<template>
  <div class="fixed inset-y-0 end-0 z-30 flex w-[34rem] max-w-full flex-col border-s border-line bg-side shadow-lg" role="dialog" :aria-label="t('iptv.look.title')" data-test="look-sheet" @keydown.esc.prevent.stop="emit('close')">
    <div class="flex items-center gap-3 border-b border-line px-4 py-3">
      <h2 class="min-w-0 grow text-[16px] font-semibold text-text">{{ t('iptv.look.title') }}</h2>
      <button ref="closeEl" type="button" class="shrink-0 rounded-sm p-1.5 text-muted hover:bg-tile-2" :aria-label="t('iptv.look.close')" @click="emit('close')"><Icon name="close" :size="16" /></button>
    </div>
    <div class="grow overflow-y-auto p-4">
      <p class="text-[13px] text-muted">{{ t('iptv.look.intro') }}</p>

      <p v-if="loading" class="mt-3 text-[13.5px] text-muted" role="status">{{ t('iptv.look.looking', { n: number(rows.length) }, rows.length) }}</p>
      <p v-else-if="loadError" class="mt-3 text-[13px] text-warn" role="alert">{{ t('iptv.look.failed', { message: loadError }) }}</p>

      <template v-else-if="look">
        <p class="mt-3 text-[13.5px] font-semibold text-text" data-test="look-summary">{{ t('iptv.look.summary', { have: number(withGuide), all: number(look.channels.length) }) }}</p>
        <p v-if="look.missing > 0" class="mt-1 text-[12.5px] text-muted">{{ t('iptv.look.missing', { n: number(look.missing) }, look.missing) }}</p>
        <p v-if="look.channels.length > 0 && suggestions === 0 && withGuide === look.channels.length" class="mt-1 text-[12.5px] text-muted">{{ t('iptv.look.nothing') }}</p>

        <ul class="mt-3 flex flex-col gap-2">
          <li v-for="c in look.channels" :key="keyOf(c)" class="rounded-sm border border-line bg-tile p-3" :data-test="'look-' + c.channel">
            <p class="min-w-0 break-words text-[14px] font-semibold text-text">{{ c.name }}<span v-if="c.group" class="ms-2 text-[12px] font-normal text-faint">{{ c.group }}</span></p>
            <p class="mt-0.5 text-[12.5px]" :class="c.guide.state === 'none' ? 'text-warn' : 'text-muted'" data-test="look-guide">{{ guideText(c) }}</p>
            <p v-if="c.guide.state === 'none' && c.twin.candidates.length === 0" class="text-[12.5px] text-faint">{{ t('iptv.look.noGuideHint') }}</p>

            <div class="mt-2 grid grid-cols-[6.5rem_minmax(0,1fr)] items-center gap-x-3 gap-y-2 text-[13px]">
              <label :for="'tw-' + keyOf(c)" class="text-faint">{{ t('iptv.look.twin.label') }}</label>
              <div class="min-w-0">
                <p v-if="c.twin.current" class="text-[12.5px] text-muted">{{ t('iptv.look.twin.current', { name: c.twin.current.name }) }}</p>
                <select v-if="c.twin.candidates.length > 0" :id="'tw-' + keyOf(c)" v-model="twinPick[keyOf(c)]" class="max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text" :disabled="busy" data-test="look-twin">
                  <option value="">{{ t('iptv.look.twin.keep') }}</option>
                  <option v-for="s in c.twin.candidates" :key="s.ref" :value="s.ref">{{ s.name }}{{ s.hd ? ' · ' + t('iptv.look.twin.hd') : '' }}{{ c.twin.suggested?.ref === s.ref ? ' · ' + t('iptv.look.twin.suggested') : '' }}</option>
                </select>
                <p v-else :id="'tw-' + keyOf(c)" class="text-[12.5px] text-muted">{{ t('iptv.look.twin.none') }}</p>
              </div>

              <label :for="'pi-' + keyOf(c)" class="text-faint">{{ t('iptv.look.picon.label') }}</label>
              <div class="min-w-0">
                <p v-if="c.picon.has" :id="'pi-' + keyOf(c)" class="text-[12.5px] text-muted">{{ t('iptv.look.picon.has') }}</p>
                <p v-else-if="c.picon.unavailable" :id="'pi-' + keyOf(c)" class="text-[12.5px] text-muted">{{ t('iptv.look.picon.unavailable') }}</p>
                <p v-else-if="c.picon.candidates.length === 0" :id="'pi-' + keyOf(c)" class="text-[12.5px] text-muted">{{ t('iptv.look.picon.none') }}<template v-if="c.picon.own"> · {{ t('iptv.look.picon.own') }}</template></p>
                <div v-else class="flex items-center gap-2">
                  <LogoThumb :key="piconPick[keyOf(c)] || 'none'" :load="() => loadPreview(piconPick[keyOf(c)] || c.picon.candidates[0].path)" :height="28" :class="piconPick[keyOf(c)] ? '' : 'opacity-40'" />
                  <select :id="'pi-' + keyOf(c)" v-model="piconPick[keyOf(c)]" class="min-w-0 max-w-full rounded-sm border border-line bg-field px-2 py-1.5 text-[13.5px] text-text" :disabled="busy" data-test="look-picon">
                    <option value="">{{ t('iptv.look.picon.keep') }}</option>
                    <option v-for="p in c.picon.candidates" :key="p.path" :value="p.path">{{ p.name }} · {{ p.country }}</option>
                  </select>
                </div>
              </div>
            </div>
          </li>
        </ul>

        <p class="mt-3 text-[12.5px] text-faint">{{ t('iptv.look.note') }}</p>

        <PlanPreview v-if="plan" class="mt-3" :plan="plan" :confirm-label="t('iptv.look.confirm')" :busy="busy" :error="error" @confirm="apply" @cancel="cancel">
          <p v-for="(c, n) in plan.changes" :key="n" class="break-words">{{ describe(c) }}</p>
        </PlanPreview>
        <template v-else>
          <p v-if="error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ error }}</p>
          <p v-if="saved" class="mt-2 text-[13px] text-ok" role="status" data-test="look-saved">{{ t('iptv.look.saved') }}</p>
          <button v-if="changeCount > 0" type="button" class="btn-primary mt-3 px-3 py-1.5" :disabled="busy" data-test="look-preview" @click="review">{{ t('iptv.look.preview', { n: number(changeCount) }, changeCount) }}</button>
        </template>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import LogoThumb from '@/components/channels/LogoThumb.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import { usePlanError } from '@/composables/usePlanError'
import type { IptvLook, IptvLookChannel, Plan, PlanChange } from '@/api/types'

const props = defineProps<{ rows: { provider: string; channel: string }[] }>()
const emit = defineEmits<{ close: []; saved: [] }>()

const { t, n: formatNumber } = useI18n()
const { planErrorMessage } = usePlanError()
const number = (v: number) => formatNumber(v)

const closeEl = ref<HTMLElement | null>(null)
const loading = ref(true)
const loadError = ref('')
const look = ref<IptvLook | null>(null)
const busy = ref(false)
const error = ref('')
const saved = ref(false)
const plan = ref<Plan | null>(null)
// What is chosen per channel: a box channel's reference / a picture's path; '' leaves it as it is.
const twinPick = reactive<Record<string, string>>({})
const piconPick = reactive<Record<string, string>>({})

const loadPreview = (path: string) => api.channels.logoPreview(path)
const keyOf = (c: { provider: string; channel: string }) => c.provider + '|' + c.channel
const withGuide = computed(() => look.value?.channels.filter((c) => c.guide.state !== 'none' && c.guide.state !== 'loading' && c.guide.state !== 'unknown').length ?? 0)
// How much the assistant has to offer, before anything is chosen.
const suggestions = computed(() => look.value?.channels.filter((c) => c.twin.suggested || (!c.picon.has && c.picon.candidates.length > 0)).length ?? 0)
const changeCount = computed(() => Object.values(twinPick).filter(Boolean).length + Object.values(piconPick).filter(Boolean).length)

function guideText(c: IptvLookChannel): string {
  return t(`iptv.look.guide.${c.guide.state}`, { source: c.guide.source ?? '' })
}

// A change of the plan in words, from what the plan itself says.
function describe(c: PlanChange): string {
  const after = (c.after ?? {}) as { name?: string; service?: string; picture?: string }
  if (c.type === 'iptv.review.twin') return t('iptv.look.change.twin', { name: after.name ?? '', service: after.service ?? '' })
  const file = (after.picture ?? '').split('/').pop()?.replace(/\.png$/, '') ?? ''
  return t('iptv.look.change.picon', { name: after.name ?? '', picon: file })
}

async function load() {
  loading.value = true
  loadError.value = ''
  for (const k of Object.keys(twinPick)) delete twinPick[k]
  for (const k of Object.keys(piconPick)) delete piconPick[k]
  try {
    const res = await api.netcast.lookAt(props.rows.map((r) => ({ provider: r.provider, channel: r.channel })))
    look.value = res
    for (const c of res.channels) {
      // The best suggestion is chosen already; a person unticks what they do not want. A twin is preset only when
      // the names are the same, a picon only for a channel without one.
      if (c.twin.suggested) twinPick[keyOf(c)] = c.twin.suggested.ref
      if (!c.picon.has && c.picon.candidates.length > 0) piconPick[keyOf(c)] = c.picon.candidates[0].path
    }
  } catch (err) {
    loadError.value = planErrorMessage(err)
  } finally {
    loading.value = false
  }
}

async function review() {
  const l = look.value
  if (!l) return
  busy.value = true
  error.value = ''
  saved.value = false
  try {
    const twins = l.channels.filter((c) => twinPick[keyOf(c)]).map((c) => ({ provider: c.provider, channel: c.channel, service: twinPick[keyOf(c)] }))
    const picons = l.channels.filter((c) => piconPick[keyOf(c)]).map((c) => ({ provider: c.provider, channel: c.channel, path: piconPick[keyOf(c)] }))
    plan.value = (await api.netcast.planLook({ twins, picons })).plan
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

function cancel() {
  plan.value = null
  error.value = ''
}

async function apply() {
  const p = plan.value
  if (!p) return
  busy.value = true
  error.value = ''
  try {
    await api.plans.apply(p.id)
    plan.value = null
    saved.value = true
    emit('saved')
    await load() // the findings now show what was taken
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  void nextTick(() => closeEl.value?.focus())
  void load()
})
</script>
