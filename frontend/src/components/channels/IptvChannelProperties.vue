<!--
  The "Properties" tab of the channel sheet (docs/IPTV_REWORK.md, §3). For now:
  what the source says about the channel, which guide it uses, one stream per
  source that has the channel (play it on the TV, test it, use it in a bouquet,
  tell it apart from the others when the match was wrong), where it is (the
  bouquets of the box, with the entry's name and picon), and hiding it. The
  edits of a bouquet entry are plans (IptvChannelBouquets).
-->
<template>
  <div class="space-y-5">
    <section :aria-label="t('iptv.sheet.about')">
      <h3 class="text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.sheet.about') }}</h3>
      <dl class="mt-2 grid grid-cols-[7rem_minmax(0,1fr)] gap-x-3 gap-y-1 text-[13.5px]">
        <dt class="text-muted">{{ t('iptv.sheet.name') }}</dt>
        <dd class="min-w-0 break-words text-text">{{ row.c.name }}</dd>
        <template v-if="row.c.group">
          <dt class="text-muted">{{ t('iptv.sheet.group') }}</dt>
          <dd class="min-w-0 break-words text-text">{{ row.c.group }}</dd>
        </template>
        <dt class="text-muted">{{ t('iptv.sheet.source') }}</dt>
        <dd class="min-w-0 break-words text-text">{{ row.source }}</dd>
        <template v-if="row.c.tvgId">
          <dt class="text-muted">{{ t('iptv.sheet.guideId') }}</dt>
          <dd class="min-w-0 break-words text-text">{{ row.c.tvgId }}</dd>
        </template>
      </dl>
      <p class="mt-1 text-[12.5px] text-faint">{{ t('iptv.sheet.fromSource') }}</p>
    </section>

    <section :aria-label="t('iptv.sheet.guide')">
      <h3 class="text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.sheet.guide') }}</h3>
      <p class="mt-2 text-[13.5px] text-text">
        <template v-if="guideName">{{ t('iptv.sheet.guideFrom', { name: guideName }) }}<span v-if="byHand" class="text-faint"> · {{ t('iptv.detail.byHand') }}</span></template>
        <template v-else-if="hasProgramme">{{ t('iptv.sheet.guideBox') }}</template>
        <template v-else-if="guideReady">{{ t('iptv.sheet.guideNone') }}</template>
        <template v-else>{{ t('common.loading') }}</template>
        <button v-if="canChangeGuide && (guideReady || guideName)" type="button" class="ms-2 text-accent hover:underline" @click="emit('changeGuide')">{{ guideName || hasProgramme ? t('iptv.detail.change') : t('iptv.sheet.guideFind') }}</button>
      </p>
      <p v-if="guideReady && !guideName && !hasProgramme" class="mt-1 text-[12.5px] text-muted">{{ t('iptv.sheet.guideNoneHint') }}</p>
      <p class="mt-1 text-[12.5px] text-faint">{{ t('iptv.sheet.guideNote') }}</p>
    </section>

    <section v-if="canManage && selfSource?.logoRef" :aria-label="t('iptv.sheet.piconSection')">
      <h3 class="text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.sheet.piconSection') }}</h3>
      <button v-if="!piconOpen" type="button" class="mt-2 rounded-sm border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" data-test="picon-open" @click="piconOpen = true">{{ t('iptv.sheet.piconChoose') }}</button>
      <ChannelLogoPicker v-else class="mt-2" :channel="{ ref: selfSource.logoRef, name: row.c.name }" :preview="ownLogo" @close="piconOpen = false" @changed="forgetLogos()" />
      <p class="mt-1 text-[12.5px] text-faint">{{ t('iptv.sheet.piconNote') }}</p>
    </section>

    <section :aria-label="t('iptv.sheet.streams', { n: sources.length })">
      <h3 class="text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.sheet.streams', { n: sources.length }) }}</h3>
      <p v-if="loading" class="mt-2 text-[13px] text-muted" role="status">{{ t('iptv.sheet.loadingSources') }}</p>
      <p v-else-if="sources.length === 0" class="mt-2 text-[13px] text-muted">{{ t('iptv.sheet.noSources') }}</p>
      <ul v-else class="mt-2 divide-y divide-line-soft rounded-sm border border-line">
        <li v-for="s in sources" :key="s.provider + '|' + s.channel" class="space-y-1.5 px-3 py-2.5" :class="isSelf(s) ? 'bg-tile' : ''">
          <div class="flex items-start gap-2">
            <span class="mt-1.5 h-2 w-2 shrink-0 rounded-full" :class="dot(s)" aria-hidden="true"></span>
            <div class="min-w-0 grow">
              <p class="truncate text-[14px] font-semibold text-text">{{ s.providerName }}<span v-if="isSelf(s)" class="ms-2 text-[12px] font-normal text-faint">{{ t('iptv.sheet.thisOne') }}</span></p>
              <p class="truncate text-[12.5px] text-muted">{{ s.name }}<span v-if="s.group"> · {{ s.group }}</span></p>
              <p v-if="results[key(s)]" class="text-[12.5px]" :class="results[key(s)] === 'ok' ? 'text-ok' : 'text-warn'" role="status">{{ resultText(key(s)) }}</p>
            </div>
          </div>
          <div class="flex flex-wrap gap-2 ps-4">
            <button v-if="canPlay" type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2 disabled:opacity-60" :disabled="busy === key(s)" @click="play(s)">{{ t('iptv.detail.play') }}</button>
            <button v-if="canManage" type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2 disabled:opacity-60" :disabled="busy === key(s)" @click="test(s)">{{ results[key(s)] === 'testing' ? t('iptv.sheet.testing') : t('iptv.sheet.test') }}</button>
            <button v-if="canManage && inBouquets > 0" type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] hover:bg-tile-2" data-test="use-this" @click="use = s">{{ t('iptv.sheet.useThis') }}</button>
            <button v-if="canManage && !isSelf(s)" type="button" class="rounded-sm border border-line px-2.5 py-1 text-[13px] text-muted hover:bg-tile-2" @click="emit('split', s, true)">{{ t('iptv.sheet.notSame') }}</button>
          </div>
        </li>
      </ul>
      <p v-if="split && canManage" class="mt-2 text-[13px] text-muted">
        {{ t('iptv.sheet.splitNote') }}
        <button type="button" class="ms-1 text-accent hover:underline" @click="emit('split', null, false)">{{ t('iptv.sheet.joinAgain') }}</button>
      </p>
      <p v-if="sources.length > 1" class="mt-2 text-[12.5px] text-faint">{{ t('iptv.sheet.streamsNote') }}</p>
      <p v-if="error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ error }}</p>
    </section>

    <IptvChannelBouquets
      v-if="row.c.ref"
      :provider="row.provider"
      :channel="row.c.ref"
      :can-manage="canManage"
      :can-make="canMake !== false"
      :use="use"
      @count="(n) => (inBouquets = n)"
      @cancel-use="use = null"
      @make="emit('bouquet')"
      @changed="emit('bouquetChanged')"
    />

    <section v-if="canHide" :aria-label="t('iptv.sheet.visibility')">
      <h3 class="text-[12.5px] font-semibold uppercase tracking-wide text-muted">{{ t('iptv.sheet.visibility') }}</h3>
      <button type="button" class="mt-2 rounded-sm border border-line px-3 py-1.5 text-[13.5px] hover:bg-tile-2" @click="emit('hide')">{{ t('iptv.sheet.hide') }}</button>
      <p class="mt-1 text-[12.5px] text-faint">{{ t('iptv.sheet.hideNote') }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import ChannelLogoPicker from '@/components/channels/ChannelLogoPicker.vue'
import { forgetLogos } from '@/components/channels/NetcastLogo.vue'
import IptvChannelBouquets from '@/components/channels/IptvChannelBouquets.vue'
import type { NetcastRow } from '@/components/channels/NetcastTile.vue'
import type { IptvChannelSource } from '@/api/types'

const props = defineProps<{
  row: NetcastRow
  sources: IptvChannelSource[]
  loading: boolean
  split: boolean
  guideName: string
  // The programme comes from somewhere (a guide file, the box's own guide).
  hasProgramme?: boolean
  guideReady?: boolean
  byHand: boolean
  canPlay: boolean
  canManage: boolean
  canChangeGuide: boolean
  canHide: boolean
  canMake?: boolean
  error?: string
}>()
const emit = defineEmits<{ split: [s: IptvChannelSource | null, on: boolean]; changeGuide: []; hide: []; bouquet: []; bouquetChanged: [] }>()

const { t } = useI18n()
const { planErrorMessage } = usePlanError()

const busy = ref('')
const use = ref<IptvChannelSource | null>(null)
const inBouquets = ref(0)
const piconOpen = ref(false)
const ownLogo = () => api.netcast.logo(props.row.token, props.row.c.id)
const results = ref<Record<string, string>>({})
const ownError = ref('')
const error = computed(() => ownError.value || props.error || '')

const selfSource = computed(() => props.sources.find((s) => isSelf(s)))
const key = (s: IptvChannelSource) => s.provider + '|' + s.channel
const isSelf = (s: IptvChannelSource) => s.provider === props.row.provider && s.channel === props.row.c.ref
function dot(s: IptvChannelSource): string {
  const r = results.value[key(s)]
  return r === 'ok' ? 'bg-ok' : r && r !== 'testing' ? 'bg-warn' : 'bg-faint'
}
function resultText(k: string): string {
  const r = results.value[k]
  if (r === 'testing') return t('iptv.sheet.testing')
  const known = ['ok', 'login', 'gone', 'unreachable', 'error', 'blocked', 'unchecked']
  return t(`iptv.sheet.result.${known.includes(r) ? r : 'error'}`)
}

async function test(s: IptvChannelSource) {
  const k = key(s)
  busy.value = k
  ownError.value = ''
  results.value = { ...results.value, [k]: 'testing' }
  try {
    const res = await api.netcast.testStream(s.provider, s.channel)
    results.value = { ...results.value, [k]: res.result }
  } catch (err) {
    const { [k]: _gone, ...rest } = results.value
    results.value = rest
    ownError.value = planErrorMessage(err)
  } finally {
    busy.value = ''
  }
}

async function play(s: IptvChannelSource) {
  busy.value = key(s)
  ownError.value = ''
  try {
    await api.netcast.playStream(s.provider, s.channel)
  } catch (err) {
    ownError.value = planErrorMessage(err)
  } finally {
    busy.value = ''
  }
}
</script>
