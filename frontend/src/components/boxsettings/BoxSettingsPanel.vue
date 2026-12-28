<!--
  DeviceHub → Box settings (docs/BOXSETTINGS_PLAN.md, S1, S3): the receiver's
  own setup menus on a phone; S3 adds changing a setting on a box that can be
  changed — always as a preview first, with the profile's PIN for a risky one. Sections on the left (a
  select below md), a search across every section, the box's own labels
  with the current value, and a "?" explaining what a setting does where
  that is not obvious. A box that can't show its menus yet says so.
-->
<template>
  <div class="mt-4">
    <p v-if="loading" class="text-[14px] text-muted">{{ t('common.loading') }}</p>
    <p v-else-if="loadFailed" class="text-[14px] text-muted"><ErrorText /></p>
    <p v-else-if="!overview?.available" class="text-[14px] text-muted">
      {{ overview?.reason === 'plugin' ? t('boxsettings.needsPlugin') : t('boxsettings.unavailable') }}
    </p>
    <template v-else>
      <p class="text-[13px] text-muted">
        <span v-if="showAll" class="me-2 rounded-full border border-warn px-2 py-0.5 text-[11.5px] font-semibold text-warn" :title="t('boxsettings.experimentalHint')">{{ t('boxsettings.experimental') }}</span>
        {{ t(overview.writes ? 'boxsettings.introWrite' : 'boxsettings.intro') }}
      </p>
      <p class="mt-1 text-[12.5px] text-faint">
        <template v-if="overview.boxLevelName">
          {{ t(groups.length > 1 ? 'boxsettings.levelAll' : 'boxsettings.level', { level: overview.boxLevelName }) }}
        </template>
        {{ ' ' }}
        <button type="button" class="text-accent hover:underline disabled:opacity-60" :disabled="reloading" @click="reload">
          {{ reloading ? t('common.loading') : t('boxsettings.reload') }}
        </button>
        <template v-if="overview.writes">
          <!-- Two actions side by side read as one ("Box erneut auslesen Oberfläche neu starten"): a separator between them. -->
          <span class="mx-1.5 text-faint" aria-hidden="true">·</span>
          <button type="button" class="text-accent hover:underline" @click="startRestart">{{ t('boxsettings.restart.button') }}</button>
        </template>
      </p>

      <div class="mt-3 flex items-center gap-2">
        <label class="relative min-w-0 flex-1">
          <span class="sr-only">{{ t('boxsettings.search') }}</span>
          <Icon name="search" :size="16" class="pointer-events-none absolute inset-y-0 start-2.5 my-auto text-faint" />
          <input
            v-model="query"
            type="search"
            :placeholder="t('boxsettings.searchPlaceholder')"
            class="w-full rounded-sm border border-line bg-field py-2 pe-2.5 ps-8 text-[13.5px] text-text"
          />
        </label>
      </div>

      <!-- A change in progress: the PIN or the "are you sure", then the preview, then what was done -->
      <section v-if="pending" class="mt-4 rounded-sm border border-line bg-tile p-4" aria-live="polite">
        <template v-if="pending.need === 'recording'">
          <p class="flex items-center gap-1.5 text-[13.5px] font-semibold text-warn">
            <Icon name="warning" :size="16" />
            {{ t('boxsettings.restart.recording', { names: pending.recordings }) }}
          </p>
          <div class="mt-3 flex flex-wrap justify-end gap-2">
            <button type="button" class="btn-secondary" @click="pending = null">{{ t('plan.cancel') }}</button>
            <button type="button" class="rounded-sm bg-onair px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="pending.busy" @click="restartAnyway">
              {{ t('boxsettings.restart.anyway') }}
            </button>
          </div>
          <p v-if="pending.error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ pending.error }}</p>
        </template>
        <template v-else-if="pending.need">
          <p class="flex items-center gap-1.5 text-[13.5px] font-semibold text-warn">
            <Icon name="warning" :size="16" />
            {{ t('boxsettings.risky.title') }}
          </p>
          <p v-for="c in pending.categories" :key="c" class="mt-1.5 text-[13px] text-text">{{ t(`boxsettings.riskWhy.${c}`) }}</p>
          <form v-if="pending.need === 'pin'" class="mt-3 flex flex-wrap items-center gap-2" @submit.prevent="submitPlan()">
            <label class="text-[13px] text-muted" for="bs-pin">{{ t('boxsettings.risky.pinAsk') }}</label>
            <input
              id="bs-pin"
              v-model="pending.pin"
              type="password"
              inputmode="numeric"
              autocomplete="off"
              class="w-28 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[13.5px] text-text"
            />
            <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" @click="pending = null">{{ t('plan.cancel') }}</button>
            <button type="submit" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="pending.busy || !pending.pin">
              {{ t('boxsettings.risky.continue') }}
            </button>
          </form>
          <div v-else class="mt-3 flex flex-wrap items-center gap-2">
            <p class="text-[13px] font-semibold text-onair">{{ t('boxsettings.risky.sure') }}</p>
            <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" @click="pending = null">{{ t('plan.cancel') }}</button>
            <button type="button" class="rounded-sm bg-onair px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="pending.busy" @click="confirmRisk">
              {{ t('boxsettings.risky.yes') }}
            </button>
          </div>
          <p v-if="pending.error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ pending.error }}</p>
        </template>
        <PlanPreview
          v-else-if="pending.plan"
          :plan="pending.plan"
          :confirm-label="pending.restart ? t('boxsettings.restart.confirm') : t('boxsettings.planConfirm', { count: pending.plan.changes.length }, pending.plan.changes.length)"
          :busy="pending.busy"
          :error="pending.error"
          :danger="pending.restart || pending.plan.warnings.some((w) => w.code === 'boxsettings.risk')"
          @confirm="apply"
          @cancel="pending = null"
        >
          <p v-if="pending.restart">{{ t('boxsettings.restart.preview') }}</p>
          <ul v-else class="flex flex-col gap-1.5">
            <li v-for="(c, i) in pending.plan.changes" :key="i">
              <span class="font-semibold">{{ lineOf(c.after).label }}</span>:
              <span class="text-muted">{{ formatChangeValue(lineOf(c.before), t, locale) }}</span>
              <span class="inline-block rtl:-scale-x-100" aria-hidden="true">→</span>
              <span>{{ formatChangeValue(lineOf(c.after), t, locale) }}</span>
            </li>
          </ul>
        </PlanPreview>
        <p v-else class="text-[13px] text-muted">{{ t('common.loading') }}</p>
      </section>

      <section v-if="done" class="mt-4 rounded-sm border border-line bg-tile p-4" role="status">
        <template v-if="done.restarted">
          <p class="text-[13.5px] text-text">{{ t('boxsettings.restart.done') }}</p>
        </template>
        <template v-else>
          <p class="text-[13.5px] text-text">{{ t('boxsettings.applied', { count: done.count }, done.count) }}</p>
          <p class="mt-1 text-[12.5px] text-muted">{{ t('boxsettings.appliedNote') }}</p>
        </template>
        <div class="mt-2 flex gap-2">
          <button v-if="!done.restarted" type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-accent hover:bg-field" @click="startRestart">{{ t('boxsettings.restart.button') }}</button>
          <button v-if="!done.restarted" type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-accent hover:bg-field" @click="undo">{{ t('boxsettings.undo') }}</button>
          <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" @click="done = null">{{ t('boxsettings.dismiss') }}</button>
        </div>
      </section>

      <!-- Search results -->
      <section v-if="searching" class="mt-4 rounded-sm border border-line bg-tile p-4">
        <p v-if="searchBusy" class="text-[13px] text-muted" role="status" data-testid="boxsettings-search-loading">{{ t('common.loading') }}</p>
        <p v-else-if="searchState === 'failed'" class="flex flex-wrap items-center gap-3 text-[13px] text-muted" role="alert" data-testid="boxsettings-search-failed">
          {{ t('boxsettings.searchFailed') }}
          <button type="button" class="btn-secondary" data-testid="boxsettings-search-retry" @click="runSearch(query.trim())">{{ t('common.retry') }}</button>
        </p>
        <p v-else-if="searchState === 'unavailable'" class="text-[13px] text-muted" data-testid="boxsettings-search-unavailable">
          {{ searchReason === 'plugin' ? t('boxsettings.needsPlugin') : t('boxsettings.unavailable') }}
        </p>
        <p v-else-if="hits.length === 0" class="text-[13px] text-muted" data-testid="boxsettings-search-empty">{{ t('boxsettings.searchEmpty', { query: query.trim() }) }}</p>
        <template v-else>
          <p class="text-[12.5px] text-faint">{{ t('boxsettings.searchCount', { count: hits.length }, hits.length) }}</p>
          <ul class="mt-1">
            <template v-for="(h, i) in hits" :key="h.sectionKey + h.item.path + i">
              <p v-if="i === 0 || hits[i - 1].sectionKey !== h.sectionKey" class="mt-3 text-[12.5px] font-semibold text-muted first:mt-1">
                <button type="button" class="hover:text-text hover:underline" @click="openSection(h.sectionKey)">{{ h.sectionTitle }}</button>
              </p>
              <BoxSettingRow
                :item="h.item"
                :title="everydayId(h.item.path) ? t(`boxsettings.everyday.item.${everydayId(h.item.path)}.title`) : undefined"
                :about="everydayId(h.item.path) ? t(`boxsettings.everyday.item.${everydayId(h.item.path)}.about`) : undefined"
                :editable="canEdit(h.item)"
                @change="(v) => startChange(h.sectionKey, h.item, v)"
              />
            </template>
          </ul>
        </template>
      </section>

      <!-- The everyday list: DreamHub's own titles and descriptions, by category -->
      <section v-else-if="everyday.length > 0 && !showAll" class="mt-4" data-testid="boxsettings-everyday">
        <h2 class="flex flex-wrap items-center gap-2 text-[15px] font-semibold text-text">
          {{ t('boxsettings.everyday.title') }}
          <span class="rounded-full border border-warn px-2 py-0.5 text-[11.5px] font-semibold text-warn" :title="t('boxsettings.experimentalHint')" data-testid="boxsettings-experimental">{{ t('boxsettings.experimental') }}</span>
        </h2>
        <p class="mt-1 text-[12.5px] text-muted">{{ t('boxsettings.everyday.intro') }}</p>
        <details v-for="g in everyday" :key="g.category" class="mt-3 rounded-sm border border-line bg-tile" :open="g === everyday[0]">
          <summary class="cursor-pointer px-4 py-2.5 text-[14px] font-semibold text-text">
            {{ t(`boxsettings.everyday.cat.${g.category}`) }}
            <span class="ms-1 text-[12px] font-normal text-faint">{{ g.items.length }}</span>
          </summary>
          <ul class="px-4 pb-2">
            <BoxSettingRow
              v-for="e in g.items"
              :key="e.id"
              :item="e.item"
              :title="t(`boxsettings.everyday.item.${e.id}.title`)"
              :about="t(`boxsettings.everyday.item.${e.id}.about`)"
              :editable="canEdit(e.item)"
              @change="(v) => startChange(e.sectionKey, e.item, v)"
            />
          </ul>
        </details>
        <details v-if="boxesStore.multi && overview?.writes" class="mt-3 rounded-sm border border-line bg-tile" data-testid="boxsettings-copy">
          <summary class="cursor-pointer px-4 py-2.5 text-[14px] font-semibold text-text">{{ t('boxsettings.copy.title') }}</summary>
          <div class="px-4 pb-3">
            <p class="text-[12.5px] text-muted">{{ t('boxsettings.copy.intro') }}</p>
            <div class="mt-2 flex flex-wrap items-center gap-2">
              <label class="text-[13px] text-muted" for="bs-copy-from">{{ t('boxsettings.copy.from') }}</label>
              <select id="bs-copy-from" v-model="copyFrom" class="rounded-sm border border-line bg-field px-2 py-1 text-[13px] text-text">
                <option v-for="b in boxesStore.others" :key="b.id" :value="b.id">{{ b.name }}</option>
              </select>
              <button type="button" class="btn-secondary" :disabled="!copyFrom || copyBusy" data-testid="boxsettings-compare" @click="compare">{{ t('boxsettings.copy.compare') }}</button>
            </div>
            <p v-if="copyError" class="mt-2 text-[12.5px] text-warn" role="alert">{{ copyError }}</p>
            <template v-if="copyRows">
              <p v-if="copyRows.length === 0" class="mt-2 text-[13px] text-muted">{{ t('boxsettings.copy.same') }}</p>
              <template v-else>
                <ul class="mt-2">
                  <li v-for="r in copyRows" :key="r.id" class="border-b border-line-soft py-2 text-[13.5px] last:border-none">
                    <label class="flex items-start gap-2">
                      <input v-model="copyPicked" type="checkbox" :value="r.id" class="mt-1" />
                      <span class="min-w-0">
                        <span class="block text-text">{{ t(`boxsettings.everyday.item.${r.id}.title`) }}</span>
                        <span class="block text-[12.5px] text-muted">{{ t('boxsettings.copy.change', { here: formatValue(r.item, t, locale), there: r.fromText }) }}</span>
                      </span>
                    </label>
                  </li>
                </ul>
                <button type="button" class="mt-3 rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="copyPicked.length === 0" data-testid="boxsettings-copy-preview" @click="copyPreview">
                  {{ t('boxsettings.copy.preview', { count: copyPicked.length }, copyPicked.length) }}
                </button>
              </template>
            </template>
          </div>
        </details>
        <section v-if="askAll" class="mt-4 rounded-sm border border-line bg-tile p-4" role="alertdialog" aria-live="polite" data-testid="boxsettings-untested">
          <p class="flex items-center gap-1.5 text-[13.5px] font-semibold text-warn">
            <Icon name="warning" :size="16" />
            {{ t('boxsettings.untested.title') }}
          </p>
          <p class="mt-1.5 text-[13px] text-text">{{ t('boxsettings.untested.text') }}</p>
          <div class="mt-3 flex flex-wrap justify-end gap-2">
            <button type="button" class="btn-secondary" @click="askAll = false">{{ t('plan.cancel') }}</button>
            <button type="button" class="rounded-sm bg-onair px-3 py-1.5 text-[13px] font-semibold text-bg" data-testid="boxsettings-all-yes" @click="showAll = true; askAll = false">{{ t('boxsettings.untested.yes') }}</button>
          </div>
        </section>
        <p v-else class="mt-4">
          <button type="button" class="text-[13.5px] text-accent hover:underline" data-testid="boxsettings-all" @click="askAll = true">{{ t('boxsettings.everyday.all') }}</button>
        </p>
      </section>

      <!-- Sections -->
      <div v-else class="mt-4 grid grid-cols-[14rem_1fr] gap-5 below-md:grid-cols-1 below-md:gap-3">
        <nav :aria-label="t('boxsettings.sections')" class="below-md:hidden">
          <template v-if="menuMode">
            <ul class="flex flex-col gap-0.5" data-testid="boxsettings-menus">
              <li v-for="g in menuGroups" :key="g.id">
                <button
                  type="button"
                  class="flex w-full items-baseline justify-between gap-2 rounded-sm px-2.5 py-1.5 text-start text-[13.5px]"
                  :class="g.id === currentMenu ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile hover:text-text'"
                  :aria-expanded="g.id === currentMenu"
                  data-testid="boxsettings-menu"
                  @click="openMenu(g.id)"
                >
                  <span class="min-w-0 truncate">{{ g.label }}</span>
                  <span class="shrink-0 text-[12px] tabular-nums text-faint">{{ g.count }}</span>
                </button>
                <ul v-if="g.id === currentMenu && g.sections.length > 1" class="mb-1 ms-3 mt-0.5 flex max-h-72 flex-col gap-0.5 overflow-y-auto border-s border-line ps-1.5" data-testid="boxsettings-menu-sections">
                  <li v-for="s in g.sections" :key="s.key">
                    <button
                      type="button"
                      class="flex w-full items-baseline justify-between gap-2 rounded-sm px-2 py-1 text-start text-[13px]"
                      :class="s.key === current ? 'font-semibold text-text' : 'text-muted hover:text-text'"
                      :aria-current="s.key === current ? 'true' : undefined"
                      @click="openSection(s.key)"
                    >
                      <span class="min-w-0 truncate">{{ s.title }}</span>
                      <span class="shrink-0 text-[12px] tabular-nums text-faint">{{ s.count }}</span>
                    </button>
                  </li>
                </ul>
              </li>
            </ul>
          </template>
          <template v-else>
          <template v-for="g in groups" :key="g.id">
            <p v-if="groups.length > 1" class="px-2.5 pb-1 pt-3 text-[12.5px] font-semibold text-muted first:pt-0">{{ g.label }}</p>
            <ul class="flex flex-col gap-0.5" :class="g.id === 'tree' ? 'max-h-[28rem] overflow-y-auto' : ''">
              <li v-for="s in g.sections" :key="s.key">
                <button
                  type="button"
                  class="flex w-full items-baseline justify-between gap-2 rounded-sm px-2.5 py-1.5 text-start text-[13.5px]"
                  :class="s.key === current ? 'bg-tile-2 font-semibold text-text' : 'text-muted hover:bg-tile hover:text-text'"
                  :aria-current="s.key === current ? 'true' : undefined"
                  @click="openSection(s.key)"
                >
                  <span class="min-w-0 truncate">{{ s.title }}</span>
                  <span class="shrink-0 text-[12px] tabular-nums text-faint">{{ s.count }}</span>
                </button>
              </li>
            </ul>
          </template>
          </template>
        </nav>
        <label class="hidden below-md:block">
          <span class="sr-only">{{ t('boxsettings.sections') }}</span>
          <select
            :value="current"
            class="w-full rounded-sm border border-line bg-field px-2.5 py-2 text-[13.5px] text-text"
            @change="openSection(($event.target as HTMLSelectElement).value)"
          >
            <optgroup v-for="g in groups" :key="g.id" :label="groups.length > 1 ? g.label : ''">
              <option v-for="s in g.sections" :key="s.key" :value="s.key">{{ s.title }} ({{ s.count }})</option>
            </optgroup>
          </select>
        </label>

        <section class="min-w-0 rounded-sm border border-line bg-tile p-4">
          <p v-if="sectionBusy" class="text-[13px] text-muted">{{ t('common.loading') }}</p>
          <p v-else-if="sectionFailed" class="text-[13px] text-muted"><ErrorText /></p>
          <template v-else-if="section">
            <h2 class="text-[15px] font-semibold text-text">{{ section.section.title }}</h2>
            <p v-if="section.section.hiddenByLevel > 0" class="mt-1 text-[12.5px] text-faint">
              {{ t('boxsettings.hidden', { count: section.section.hiddenByLevel }, section.section.hiddenByLevel) }}
            </p>
            <p v-if="section.items.length === 0" class="mt-2 text-[13px] text-muted">{{ t('boxsettings.sectionEmpty') }}</p>
            <ul v-else class="mt-2">
              <template v-for="(it, i) in section.items" :key="it.path + i">
                <li v-if="it.kind === 'heading'" class="pb-1 pt-4 text-[13px] font-semibold text-muted first:pt-1">{{ it.label }}</li>
                <BoxSettingRow v-else :item="it" :editable="canEdit(it)" @change="(v) => startChange(current, it, v)" />
              </template>
            </ul>
          </template>
        </section>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { ApiError, api } from '@/api/client'
import ErrorText from '@/components/ErrorText.vue'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import BoxSettingRow from '@/components/boxsettings/BoxSettingRow.vue'
import { usePlanError } from '@/composables/usePlanError'
import { BOX_MENUS, formatChangeValue, formatValue, helpKey, isChangeable } from '@/lib/boxSettings'
import { useBoxesStore } from '@/stores/boxes'
import type {
  BoxSettingCompareRow,
  BoxSettingEverydayGroup,
  BoxSetting,
  BoxSettingChange,
  BoxSettingChangeRequest,
  BoxSettingHit,
  BoxSettingSection,
  BoxSettingsOverview,
  Plan,
} from '@/api/types'

const { t, te, locale } = useI18n()
const { planErrorMessage } = usePlanError()

const loading = ref(true)
const loadFailed = ref(false)
const overview = ref<BoxSettingsOverview | null>(null)

const current = ref('')
// The everyday list shows first; "All settings" opens the box's own menus.
const everyday = ref<BoxSettingEverydayGroup[]>([])
// Take over the everyday settings of another box (E4): compare, tick, then the usual preview.
const boxesStore = useBoxesStore()
const copyFrom = ref('')
const copyBusy = ref(false)
const copyError = ref('')
const copyRows = ref<BoxSettingCompareRow[] | null>(null)
const copyPicked = ref<string[]>([])
async function compare() {
  copyBusy.value = true
  copyError.value = ''
  copyRows.value = null
  try {
    const r = await api.boxSettings.compare(copyFrom.value)
    if (!r.available) {
      copyError.value = t('boxsettings.copy.unavailable')
      return
    }
    copyRows.value = r.rows.filter((x) => isChangeable(x.item))
    copyPicked.value = copyRows.value.map((x) => x.id)
  } catch {
    copyError.value = t('boxsettings.copy.failed')
  } finally {
    copyBusy.value = false
  }
}
function copyPreview() {
  const rows = (copyRows.value ?? []).filter((r) => copyPicked.value.includes(r.id))
  if (rows.length === 0) return
  done.value = null
  begin(
    rows.map((r) => ({ section: r.sectionKey, path: r.item.path, value: r.from as BoxSettingChangeRequest['value'] })),
    [...new Set(rows.filter((r) => r.item.risk && r.item.riskCategory).map((r) => r.item.riskCategory as string))],
  )
}
const showAll = ref(false)
const askAll = ref(false) // "All settings" asks first: they are untested
async function loadEveryday() {
  try {
    const r = await api.boxSettings.everyday()
    everyday.value = r.available ? r.groups : []
  } catch {
    everyday.value = [] // the list is a convenience; the menus below still work
  }
}
const section = ref<{ section: BoxSettingSection; items: BoxSetting[] } | null>(null)
const sectionBusy = ref(false)
const sectionFailed = ref(false)

// The sections in two groups: the box's own setup menus, and — on a Dreambox —
// the rest of its config tree by key name.
// On a box with a config tree every section sits under a menu (backend menus.go):
// the list is then the menus, named like a VU+ box's, and a menu opens its sections.
const menuMode = computed(() => (overview.value?.sections ?? []).some((s) => !!s.menu))
const menuGroups = computed(() => {
  const all = overview.value?.sections ?? []
  return BOX_MENUS.map((id) => ({ id: id as string, label: t(`boxsettings.menu.${id}`), sections: all.filter((s) => s.menu === id) }))
    .filter((g) => g.sections.length > 0)
    .map((g) => ({ ...g, count: g.sections.reduce((n, s) => n + s.count, 0) }))
})
const currentMenu = computed(() => (overview.value?.sections ?? []).find((s) => s.key === current.value)?.menu ?? '')
const groups = computed(() => {
  if (menuMode.value) return menuGroups.value
  const all = overview.value?.sections ?? []
  const menus = all.filter((s) => s.group !== 'tree')
  const tree = all.filter((s) => s.group === 'tree')
  const out = [{ id: 'menus', label: t('boxsettings.menusGroup'), sections: menus }]
  if (tree.length > 0) out.push({ id: 'tree', label: t('boxsettings.treeGroup'), sections: tree })
  return out.filter((g) => g.sections.length > 0)
})

// --- Changing a setting (S3) -----------------------------------------------------------
// A change becomes a plan on the server. A risky one first asks for the
// profile's PIN (or, for a profile without one, an "are you sure"); the answer
// to the first try tells which.
interface Pending {
  requests: BoxSettingChangeRequest[]
  categories: string[] // why the risky step is there
  plan: Plan | null
  need: 'pin' | 'confirm' | 'recording' | null
  restart?: boolean // the plan is a GUI restart (S4), not a change
  confirmRecording?: boolean
  recordings?: string // names of the recordings a restart would cut
  pin: string
  busy: boolean
  error: string
}
const pending = ref<Pending | null>(null)
const done = ref<{ count: number; undo: BoxSettingChangeRequest[]; restarted?: boolean } | null>(null)

const canEdit = (item: BoxSetting) => !!overview.value?.writes && isChangeable(item)
const lineOf = (x: unknown) => x as BoxSettingChange

function startChange(section: string, item: BoxSetting, value: BoxSettingChangeRequest['value']) {
  done.value = null
  begin([{ section, path: item.path, value }], item.risk && item.riskCategory ? [item.riskCategory] : [])
}

function begin(requests: BoxSettingChangeRequest[], categories: string[]) {
  pending.value = { requests, categories, plan: null, need: null, pin: '', busy: false, error: '' }
  void submitPlan()
}

async function submitPlan(confirm = false) {
  const p = pending.value
  if (!p) return
  p.busy = true
  p.error = ''
  try {
    const res = p.restart
      ? await api.boxSettings.restartGui(!!p.confirmRecording)
      : await api.boxSettings.plan(p.requests, { pin: p.pin || undefined, confirmRisk: confirm || undefined })
    p.plan = res.plan
    p.need = null
    // the plan names every risky line, so the reasons shown are true even for an undo
    p.categories = [...new Set(res.plan.changes.map((c) => lineOf(c.after).riskCategory).filter((c): c is NonNullable<typeof c> => !!c))]
  } catch (err) {
    const code = err instanceof ApiError ? err.code : ''
    if (code === 'pin_required' || code === 'pin_wrong') {
      p.need = 'pin'
      p.pin = ''
      p.error = code === 'pin_wrong' ? t('boxsettings.risky.pinWrong') : ''
    } else if (code === 'boxsettings_risk_unconfirmed') {
      p.need = 'confirm'
    } else if (code === 'gui_restart_recording') {
      p.need = 'recording'
      p.recordings = String((err instanceof ApiError && (err.details as Record<string, unknown> | undefined)?.names) || '')
    } else {
      p.error = planErrorMessage(err)
    }
  } finally {
    p.busy = false
  }
}
const confirmRisk = () => submitPlan(true)

// "Restart GUI": saves a change at once and applies the ones that need it. Previewed like any change.
function startRestart() {
  done.value = null
  pending.value = { requests: [], categories: [], plan: null, need: null, pin: '', busy: false, error: '', restart: true }
  void submitPlan()
}
function restartAnyway() {
  if (pending.value) pending.value.confirmRecording = true
  void submitPlan()
}

async function apply() {
  const p = pending.value
  if (!p?.plan) return
  p.busy = true
  p.error = ''
  try {
    await api.plans.apply(p.plan.id)
    if (p.restart) {
      done.value = { count: 0, undo: [], restarted: true }
      pending.value = null
      return
    }
    done.value = {
      count: p.plan.changes.length,
      undo: p.plan.changes.map((c) => ({ section: lineOf(c.before).section, path: lineOf(c.before).path, value: lineOf(c.before).value as BoxSettingChangeRequest['value'] })),
    }
    pending.value = null
    await refreshView()
  } catch (err) {
    p.error = planErrorMessage(err)
    p.busy = false
  }
}

// Undo is a change like any other: a preview with the old values.
function undo() {
  const d = done.value
  if (!d) return
  done.value = null
  begin(d.undo, [])
}

// What the box holds now, in the section on screen and in the search results.
async function refreshView() {
  try {
    if (searching.value) await runSearch(query.value.trim())
    else if (current.value) section.value = await api.boxSettings.section(current.value)
  } catch {
    /* the old view stays; the reload link reads the box again */
  }
}

// ?bq= comes from the global search: the setting's name typed into the search.
const query = ref(typeof useRoute().query.bq === 'string' ? (useRoute().query.bq as string) : '')
const hits = ref<BoxSettingHit[]>([])
// What the search says: asking, answered (a list may be empty), the box has no catalogue, or the request failed.
const searchState = ref<'idle' | 'loading' | 'done' | 'unavailable' | 'failed'>('idle')
const searchReason = ref('')
const searchBusy = computed(() => searchState.value === 'loading')
const searching = computed(() => query.value.trim().length >= 2)

// A menu opens on its first section that has settings.
function openMenu(id: string) {
  const g = menuGroups.value.find((x) => x.id === id)
  const first = g ? firstWithSettings(g.sections) : undefined
  if (first) void openSection(first.key)
}

async function openSection(key: string) {
  current.value = key
  query.value = ''
  sectionBusy.value = true
  sectionFailed.value = false
  try {
    const res = await api.boxSettings.section(key)
    if (current.value === key) section.value = res
  } catch {
    if (current.value === key) sectionFailed.value = true
  } finally {
    if (current.value === key) sectionBusy.value = false
  }
}

// Search as the person types, but not on every key and never out of order:
// the results of the previous text are gone from the first key on, a newer
// request drops the older one, and only the newest may set hits or state (W54).
// The receiver's catalogue is searched in the receiver's language (English); the
// everyday list is shown in DreamHub's. A text in the UI language (its label,
// words of its explanation) is matched here and merged with the native hits by
// setting path: the native section, value and rights win (W53).
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
const everydayItems = computed(() => everyday.value.flatMap((g) => g.items))
const everydayId = (path: string) => everydayItems.value.find((e) => e.item.path === path)?.id
function everydayHits(text: string): BoxSettingHit[] {
  const words = fold(text).split(/\s+/).filter(Boolean)
  if (words.length === 0) return []
  const out: BoxSettingHit[] = []
  for (const e of everydayItems.value) {
    const help = `boxsettings.help.${helpKey(e.item.path)}`
    const hay = fold([t(`boxsettings.everyday.item.${e.id}.title`), t(`boxsettings.everyday.item.${e.id}.about`), te(help) ? t(help) : ''].join(' '))
    if (!words.every((w) => hay.includes(w))) continue
    out.push({ sectionKey: e.sectionKey, sectionTitle: overview.value?.sections.find((x) => x.key === e.sectionKey)?.title ?? e.sectionKey, item: e.item })
  }
  return out
}
function mergeHits(native: BoxSettingHit[], extra: BoxSettingHit[]): BoxSettingHit[] {
  const all = [...native]
  for (const h of extra) {
    if (all.some((x) => x.item.path === h.item.path)) continue // the box's own hit stays
    // Next to the other hits of its section, so the section's title is not repeated.
    let at = -1
    all.forEach((x, i) => {
      if (x.sectionKey === h.sectionKey) at = i
    })
    all.splice(at + 1 || all.length, 0, h)
  }
  return all
}

let timer: ReturnType<typeof setTimeout> | undefined
let seq = 0
let inFlight: AbortController | undefined
async function runSearch(text: string) {
  const mine = ++seq
  inFlight?.abort()
  const ctl = (inFlight = new AbortController())
  searchState.value = 'loading'
  try {
    const res = await api.boxSettings.search(text, ctl.signal)
    if (mine !== seq) return
    hits.value = res.available === false ? [] : mergeHits(res.hits, everydayHits(text))
    searchReason.value = res.available === false ? (res.reason ?? '') : ''
    searchState.value = res.available === false ? 'unavailable' : 'done'
  } catch {
    if (mine !== seq) return
    hits.value = []
    searchState.value = 'failed'
  }
}
watch(query, (q) => {
  clearTimeout(timer)
  seq++ // an answer still on its way is for text that is gone
  inFlight?.abort()
  hits.value = []
  const text = q.trim()
  if (text.length < 2) {
    searchState.value = 'idle'
    return
  }
  searchState.value = 'loading'
  timer = setTimeout(() => void runSearch(text), 250)
})

// The box's menus are read once and kept on the server for a while; this
// reads them again (slow on a VU+: a few seconds).
// The first menu that has settings: some menus have none (the One's remote
// control menu), and opening on an empty page looks broken.
const firstWithSettings = <T extends { count: number }>(sections: T[]): T | undefined => sections.find((s) => s.count > 0) ?? sections[0]

const reloading = ref(false)
async function reload() {
  reloading.value = true
  try {
    overview.value = await api.boxSettings.overview(true)
    const keep = overview.value.sections.find((s) => s.key === current.value) ?? firstWithSettings(overview.value.sections)
    if (keep) await openSection(keep.key)
    await loadEveryday()
  } catch {
    loadFailed.value = true
  } finally {
    reloading.value = false
  }
}

onMounted(async () => {
  try {
    overview.value = await api.boxSettings.overview()
    const first = firstWithSettings(overview.value.sections)
    if (overview.value.available && first) await openSection(first.key)
    if (overview.value.available) await loadEveryday()
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
})
</script>
