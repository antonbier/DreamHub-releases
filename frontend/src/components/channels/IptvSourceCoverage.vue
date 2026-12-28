<!--
  How much of a source has a programme (docs/IPTV_REWORK.md §5, "Programme"):
  asked on request, not on its own — it reads the guide for every channel of
  the source, in batches. Says how many have one and names the first that have
  none. The guide files are DreamHub's cache; a file still loading says so and
  can be asked again.
-->
<template>
  <div>
    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] text-text hover:bg-tile-2 disabled:opacity-50" :disabled="busy" data-test="coverage-check" @click="check">
        {{ busy ? t('iptv.coverage.checking') : result ? t('iptv.coverage.again') : t('iptv.coverage.check') }}
      </button>
      <p v-if="result" class="text-[13.5px] text-text" role="status">
        {{ t('iptv.coverage.result', { have: number(result.have), all: number(result.all) }) }}
        <span v-if="result.loading" class="text-muted"> · {{ t('iptv.coverage.loading') }}</span>
      </p>
    </div>
    <p v-if="error" class="mt-1 text-[13px] text-warn" role="alert">{{ error }}</p>
    <template v-if="result && result.without.length > 0">
      <h4 class="mt-2 text-[13px] font-semibold text-text">{{ t('iptv.coverage.without', { n: number(result.all - result.have) }, result.all - result.have) }}</h4>
      <ul class="mt-1 flex flex-wrap gap-x-4 gap-y-0.5 text-[13px] text-muted">
        <li v-for="n in result.without" :key="n">{{ n }}</li>
      </ul>
      <p v-if="result.all - result.have > result.without.length" class="mt-1 text-[12.5px] text-faint">{{ t('iptv.coverage.more', { n: number(result.all - result.have - result.without.length) }) }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import type { IptvList } from '@/api/types'

const props = defineProps<{ sourceId: string; readList: (sid: string) => Promise<IptvList | undefined> }>()
const { t, n: formatNumber } = useI18n()
const { planErrorMessage } = usePlanError()
const number = (v: number) => formatNumber(v)

const BATCH = 400
const SHOWN = 12
const busy = ref(false)
const error = ref('')
const result = ref<{ have: number; all: number; without: string[]; loading: boolean } | null>(null)

async function check() {
  busy.value = true
  error.value = ''
  try {
    const list = await props.readList(props.sourceId)
    if (!list) {
      error.value = t('iptv.coverage.noList')
      return
    }
    // a channel's number in the list is what the guide is asked by; the name is shown once
    const seen = new Set<number>()
    const channels = list.channels.filter((c) => !c.adult && !seen.has(c.id) && seen.add(c.id))
    let have = 0
    let loading = false
    const without: string[] = []
    for (let i = 0; i < channels.length; i += BATCH) {
      const part = channels.slice(i, i + BATCH)
      const res = await api.netcast.guide(list.token, part.map((c) => c.id))
      loading = loading || res.loading
      for (const c of part) {
        const g = res.programmes[String(c.id)]
        if (g && (g.now || g.next)) have++
        else if (without.length < SHOWN) without.push(c.name)
      }
    }
    result.value = { have, all: channels.length, without, loading }
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>
