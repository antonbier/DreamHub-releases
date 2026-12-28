<!--
  One nav entry for everything that can be added (docs/APPSHUB_PLAN.md,
  App10), in three tabs in a fixed order, each opening with one sentence —
  - Packages: the box's own DreamOS software (gear: where it comes from)
  - Extensions: small add-ons for DreamHub itself (docs/archive/EXTENSIONHUB_PLAN.md)
  - Docker: optional extra apps in containers (gear: Docker settings)
  The page remembers the last tab per viewer; ?tab= still wins, and the
  old values (apps, system) lead to their new tab.
-->
<template>
  <div class="mx-auto max-w-content p-6 below-md:p-4">
    <div class="flex items-center gap-3">
      <Icon name="extension" :size="24" class="text-muted" />
      <h1 class="text-[26px] font-bold">{{ hubTitle('apps', 'hub.apps') }}</h1>
    </div>

    <p v-if="!admin" class="mt-4 text-[14px] text-muted">{{ t('apps.adminOnly') }}</p>
    <BoxNeedsDreamHub v-else-if="navigation.navigation && !navigation.isFull" class="mt-4" />
    <template v-else>
    <!-- One update notion for packages and containers (App14). -->
    <!-- R3-4-02: the page names its three kinds of add-on before the tabs,
         so someone who wants "an app" sees where each kind is. -->
    <p class="mt-2 text-[14px] text-muted" data-test="apps-lead">{{ lead }}</p>
    <UpdatesSummary @changed="reloadKey++" />
    <TabBar v-model="tab" class="mt-4" :items="tabItems" />
    <!-- Each tab opens with one plain sentence (TabIntro), so the three
         kinds of "add-on" can't be mistaken for each other. -->
    <PackagesTab v-if="tab === 'packages'" :key="reloadKey" />
    <ExtensionsTab v-else-if="tab === 'extensions'" @packages="tab = 'packages'" />
    <DockerTab v-else :key="reloadKey" />
    </template>
  </div>
</template>

<script setup lang="ts">
import TabBar from '@/components/TabBar.vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import BoxNeedsDreamHub from '@/components/BoxNeedsDreamHub.vue'
import Icon from '@/components/Icon.vue'
import DockerTab from '@/components/apps/DockerTab.vue'
import ExtensionsTab from '@/components/apps/ExtensionsTab.vue'
import PackagesTab from '@/components/apps/PackagesTab.vue'
import UpdatesSummary from '@/components/apps/UpdatesSummary.vue'
import { useNavigationStore } from '@/stores/navigation'
import { useHubLabel } from '@/composables/useHubLabel'
import { useAuth } from '@/composables/useAuth'

const { t } = useI18n()
// Bumped after "Update all": the tabs load their lists again.
const reloadKey = ref(0)
const { hubTitle } = useHubLabel()
const auth = useAuth()
const admin = auth.can('system')
const navigation = useNavigationStore()
const route = useRoute()
const router = useRouter()

type Tab = 'packages' | 'extensions' | 'docker'
const allTabs: Tab[] = ['packages', 'extensions', 'docker']
// The container image has no Docker of its own to manage (docs/archive/PLAN_UNRAID.md).
const tabs = computed(() => allTabs.filter((id) => id !== 'docker' || !auth.container.value))
const tabItems = computed(() => tabs.value.map((id) => ({ id, label: t(`apps.tabs.${id}`) })))
// The lead names only the tabs this installation shows (no containers in a container).
const lead = computed(() => {
  const names = { packages: t('apps.tabs.packages'), extensions: t('apps.tabs.extensions'), docker: t('apps.tabs.docker') }
  return tabs.value.includes('docker') ? t('apps.lead', names) : t('apps.leadNoDocker', names)
})
const LAST_TAB_KEY = 'dreamhub.apps.tab'
// The tab ids before App10 (Apps, System) lead to where their content is now.
const oldTabs: Record<string, Tab> = { apps: 'docker', system: 'packages' }

function lastTab(): Tab | undefined {
  try {
    return tabs.value.find((x) => x === localStorage.getItem(LAST_TAB_KEY))
  } catch {
    return undefined
  }
}

function fromQuery(): Tab | undefined {
  const q = route.query.tab
  const wanted = typeof q === 'string' ? (tabs.value.find((x) => x === q) ?? oldTabs[q]) : undefined
  return wanted && tabs.value.includes(wanted) ? wanted : undefined
}

const tab = ref<Tab>(fromQuery() ?? lastTab() ?? 'packages')
watch(
  tab,
  (t) => {
    try {
      localStorage.setItem(LAST_TAB_KEY, t)
    } catch {
      // private window or blocked storage: the page just doesn't remember
    }
    router.replace({ query: { ...route.query, tab: t === 'packages' ? undefined : t } })
  },
  { immediate: true },
)
</script>
