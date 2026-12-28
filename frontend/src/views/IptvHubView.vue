<!--
  IPTV (/iptv, docs/IPTV_REWORK.md): the one place for internet channels, one
  page with no tabs. The channels are browsed on the page itself (IptvChannels);
  the sources are set up from its navigation — Add source, Manage sources, the
  Sources & programme sheet — and a bouquet is made where the channels are
  ("To bouquet…", new or existing). The tabs this page used to have (Bouquets, Guide,
  Providers, Netcast) are gone; their old addresses (?tab=…) are turned into
  the sheet or dialog that took their place (lib/iptvLinks.ts). With no source
  at all the page asks for the first one, with the add dialog right there,
  instead of showing an empty list. Adding, changing and removing a source is
  for those who manage the channel list.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="stream" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('netcast', 'hub.iptv') }}</h1>
    </div>
    <p class="mt-1 text-[13.5px] text-muted">{{ t('iptv.intro') }}</p>

    <HubStatusBanner :item="item" />
    <VavooProxyLine />

    <p v-if="loading" class="mt-5 text-[14px] text-muted">{{ t('common.loading') }}</p>
    <!-- A failed read is not "no source": with nothing known, say so and offer to try again. -->
    <section v-else-if="loadFailed" class="mt-5 rounded-sm border border-line bg-tile p-5" role="alert" aria-labelledby="iptv-failed" data-test="iptv-load-failed">
      <h2 id="iptv-failed" class="text-[16px] font-semibold">{{ t('iptv.loadFailed.title') }}</h2>
      <p class="mt-1 text-[13.5px] text-muted">{{ t('iptv.loadFailed.body') }}</p>
      <button type="button" class="btn-primary mt-3" data-test="iptv-retry" @click="loadProviders">{{ t('common.retry') }}</button>
    </section>
    <section v-else-if="!hasProvider" class="mt-5 rounded-sm border border-line bg-tile p-5" aria-labelledby="iptv-first">
      <h2 id="iptv-first" class="text-[16px] font-semibold">{{ t('iptv.empty.title') }}</h2>
      <p class="mt-1 text-[13.5px] text-muted">{{ manage ? t('iptv.empty.body') : t('iptv.empty.viewer') }}</p>
      <button v-if="manage" type="button" class="btn-primary mt-3" data-test="first-add" @click="addOpen = true">{{ t('iptv.sources.add') }}</button>
    </section>
    <template v-else>
      <p v-if="partial" class="mt-2 text-[12.5px] text-warn" role="status" data-test="iptv-partial">{{ t('iptv.partial') }}</p>
      <!-- R3-3-04/05: where a source's actions are, and why the feeds do not
           carry these channels (the box's port 8001 cannot serve them). -->
      <p v-if="manage" class="mt-2 text-[12.5px] text-faint" data-test="iptv-menu-hint">{{ menuHint }}</p>
      <p class="mt-0.5 text-[12.5px] text-faint" data-test="iptv-other-players">{{ manage ? t('iptv.otherPlayers', { feeds: t('feeds.title') }) : t('iptv.otherPlayersViewer', { feeds: t('feeds.title') }) }}</p>
      <IptvChannels class="mt-4" />
    </template>

    <IptvAddSource v-if="addOpen" :netcast-installed="netcastInstalled" @close="addOpen = false" @added="loadProviders" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import Icon from '@/components/Icon.vue'
import HubStatusBanner from '@/components/HubStatusBanner.vue'
import IptvAddSource from '@/components/channels/IptvAddSource.vue'
import IptvChannels from '@/components/channels/IptvChannels.vue'
import VavooProxyLine from '@/components/channels/VavooProxyLine.vue'
import { useAuth } from '@/composables/useAuth'
import { useHubLabel } from '@/composables/useHubLabel'
import { iptvQuery, isOldIptvLink } from '@/lib/iptvLinks'
import { useNavigationStore } from '@/stores/navigation'

const { t } = useI18n()
const { hubTitle } = useHubLabel()
const { can } = useAuth()
const route = useRoute()
const router = useRouter()
const navigation = useNavigationStore()

const item = computed(() => navigation.navigation?.sections.flatMap((s) => s.items).find((i) => i.path === '/iptv'))
const manage = computed(() => can('channels.manage'))
const menuHint = computed(() =>
  t('iptv.menuHint', {
    programme: t('iptv.sources.programme').replace(/\s*…$/, ''),
    settings: t('iptv.sources.settings').replace(/\s*…$/, ''),
    refresh: t('iptv.sources.refresh'),
  }),
)

// Whether a source is set up: one that was added or a Netcast source.
const loading = ref(true)
const hasProvider = ref(false)
// A read that failed is told apart from "no source": loadFailed when nothing is
// known (no source found and a read failed), partial when a source is known but
// the other read failed.
const loadFailed = ref(false)
const partial = ref(false)
const netcastInstalled = ref(false)
const addOpen = ref(false)

async function loadProviders() {
  loading.value = true
  const [providers, netcast] = await Promise.allSettled([manage.value ? api.channels.iptvProviders() : Promise.resolve({ providers: [] }), api.netcast.sources()])
  const added = providers.status === 'fulfilled' ? providers.value.providers.length : 0
  const found = netcast.status === 'fulfilled' ? netcast.value : null
  netcastInstalled.value = !!found && (found.installed || found.available)
  hasProvider.value = added > 0 || (found?.sources.length ?? 0) > 0
  const anyFailed = providers.status === 'rejected' || netcast.status === 'rejected'
  loadFailed.value = anyFailed && !hasProvider.value
  partial.value = anyFailed && hasProvider.value
  loading.value = false
}

// An old ?tab= link followed while this page is open (the router handles the
// ones that arrive from elsewhere).
watch(
  () => route.query,
  (q) => {
    if (isOldIptvLink(q)) void router.replace({ path: '/iptv', query: iptvQuery(q) })
  },
)
onMounted(() => void loadProviders())
</script>
