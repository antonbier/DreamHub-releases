<!--
  Editing one bouquet on a phone (docs/archive/CHANNELHUB_PLAN.md, C2). Every move,
  removal, addition, heading and rename goes into a draft first — shown
  live, nothing sent. "Review" turns the draft into one plan
  (POST /api/v1/channels/bouquet/plan) that lists the changes in words;
  confirming applies it with a backup first and a check afterwards (the
  backend restores the backup if anything differs).

  The ticks are always there (docs/CHANNEL_PROGRESS.md, R1): the ticked
  entries can be moved or copied into another bouquet, removed, or sent to a
  place, the start or the end. Moving or copying into another bouquet makes
  that bouquet part of the same draft: the plan then covers both, with one
  backup and one restore (POST /api/v1/channels/bouquets/draft/plan).

  One action bar sits at the bottom of the window (sticky inside the page's
  scrolling area, never at the end of the list): without a selection it adds
  channels or a heading, with one it offers Move, Copy, Remove and More.
  Stream, service type and guide are for internet entries only; in a mixed
  selection the bar names the entries they apply to and the ones it skips.
  Shift-click ticks a range; "Sort" sorts the ticked entries by a rule among
  their own places; "Parental control" uses the box's own (ChannelLockSheet,
  a plan of its own: the PIN is typed once and not kept); the move dialog can
  make a new bouquet first (its own plan with its own backup, the draft is
  not touched). The picture of a row opens the logo picker.

  The editor's root is `relative` on purpose: it is the containing block of
  everything inside, the visually hidden labels (sr-only is position:absolute)
  included. Without it such a label sat against the page and made the document
  taller than the window (2982 px against 900, measured on the box). No comment
  inside the template before the root: that would make the root a fragment.

  Moving: a row's own buttons (up, down, to a number) work everywhere; on
  a desktop rows can also be dragged by their handle. Dragging alone would
  be neither accessible nor usable on a touch screen.
-->
<template>
  <div class="relative flex flex-1 flex-col">
    <div class="pb-4">
    <div class="min-w-0">
    <p v-if="filtering" class="mb-2 text-[12.5px] text-faint">{{ t('channels.select.filterNote') }}</p>

    <ol class="flex flex-col">
      <li
        v-for="(row, i) in draft"
        v-show="visible(row)"
        :key="row.key"
        class="border-b border-line-soft last:border-none"
        :class="{ 'opacity-40': dragging === i }"
        @dragover.prevent
        @drop.prevent="dropOn(i)"
      >
        <div class="flex min-h-[52px] items-center gap-2 py-1.5">
          <!-- The label makes the tap area 44 px wide and high without a bigger box. -->
          <label v-if="!row.marker" class="-ms-3 flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center">
            <input
              type="checkbox"
              class="h-5 w-5 accent-[var(--accent)]"
              :checked="ticked.has(row.key)"
              :aria-label="t('channels.select.tick', { name: row.name })"
              data-test="row-tick"
              @click="tickClick($event, row.key)"
              @change="tickChange(row.key)"
            />
          </label>
          <span v-else class="w-5 shrink-0" aria-hidden="true" />
          <span
            draggable="true"
            class="flex h-9 w-6 shrink-0 cursor-grab items-center justify-center text-faint below-md:hidden"
            :aria-hidden="true"
            @dragstart="dragging = i"
            @dragend="dragging = null"
          >
            <Icon name="menu" :size="16" />
          </span>
          <span class="w-6 shrink-0 text-end text-[12px] tabular-nums text-faint">{{ numbers[i] || '' }}</span>
          <button
            v-if="!row.marker && row.ref"
            type="button"
            class="flex w-11 shrink-0 justify-center rounded-sm py-1 hover:bg-tile-2"
            :aria-label="t('channels.logo.tap', { name: row.name })"
            data-test="row-picture"
            @click="openSheet(row.key)"
          >
            <ChannelLogo source="channels" :service-reference="row.ref" :service-name="row.name" :height="20" />
          </button>
          <span v-else-if="!row.marker" class="w-11 shrink-0" />
          <button
            type="button"
            class="min-w-0 flex-1 rounded-sm px-1 py-1 text-start hover:bg-tile-2"
            data-test="row-name"
            @click="openSheet(row.key)"
          >
            <span v-if="row.marker" class="block truncate text-[12.5px] font-semibold text-faint">{{ row.name }}</span>
            <span v-else class="flex items-center gap-1.5">
              <span class="truncate text-[14.5px] text-text">{{ row.name }}</span>
              <StreamBadge :stream="row.stream" :source="row.source" :vavoo="row.vavoo" />
              <AccessBadges :pay="row.pay" :locked="row.locked" />
            </span>
            <span v-if="row.added" class="text-[11.5px] text-accent">{{ t('channels.edit.added') }}</span>
          </button>
          <button type="button" class="h-9 w-9 shrink-0 rounded-sm text-muted hover:bg-tile-2 hover:text-text disabled:opacity-30" :disabled="neighbour(i, -1) < 0" :aria-label="t('channels.edit.up', { name: row.name })" @click="move(i, neighbour(i, -1))">
            <Icon name="chevron-up" :size="16" />
          </button>
          <button type="button" class="h-9 w-9 shrink-0 rounded-sm text-muted hover:bg-tile-2 hover:text-text disabled:opacity-30" :disabled="neighbour(i, 1) < 0" :aria-label="t('channels.edit.down', { name: row.name })" @click="move(i, neighbour(i, 1))">
            <Icon name="chevron-down" :size="16" />
          </button>
        </div>

      </li>
    </ol>
    <p v-if="draft.length === 0" class="py-3 text-[13.5px] text-muted">{{ t('channels.edit.empty') }}</p>
    </div>
    </div>

    <ChannelSideSheet
      v-if="sheetRow"
      :key="sheetRow.key"
      :row="sheetRow"
      :number="numbers[sheetIndex] || 0"
      :count="channelCount"
      :bouquet-ref="bouquet.ref"
      @close="sheetKey = ''"
      @rename="renameRow(sheetIndex, $event)"
      @number="moveToNumber(sheetIndex, $event)"
      @remove="removeRow(sheetIndex)"
      @stream="sheetThen((r) => openEntry('edit', [r]))"
      @lock="sheetThen((r) => lockRow(r))"
      @identity="sheetThen((r) => openEntry('identity', [r]))"
    />

    <!-- The one action bar: always at the bottom of the window, whatever the length of the list. What it offers
         follows the selection; every dialog opens above it, inside the bar's own scrolling area. -->
    <div class="sticky bottom-0 z-10 -mx-1 mt-auto border-t border-line bg-bg px-1 py-3" role="toolbar" :aria-label="t('channels.bar.label')" data-test="action-bar">
      <div v-if="hasPanel" class="mb-3 max-h-[55vh] overflow-y-auto" data-test="bar-panel">
        <p v-if="resultNote" class="mb-2 text-[13px] text-ok" role="status" data-test="result-note">{{ resultNote }}</p>
        <EntryEditSheet v-if="entryDlg" :key="entryDlg.id" :items="entryDlg.items" :left-out="entryDlg.skipped" :mode="entryDlg.mode" :blocked="dirty" @close="entryDlg = null" @done="entryDone" />
        <ChannelLockSheet v-if="lockDlg" :key="lockDlg.id" :items="lockDlg.items" :lock="lockDlg.lock" @close="lockDlg = null" @done="lockDone" />

        <!-- Move or copy: pick the bouquet. Nothing is written. -->
        <div v-if="dlg" class="rounded-sm border border-line bg-tile p-3 text-[13.5px]" role="group" :aria-label="t(`channels.select.dialog.${dlg.mode}Title`, { n: selectedRows.length }, selectedRows.length)" data-test="move-dialog">
          <h3 class="font-semibold text-text">{{ t(`channels.select.dialog.${dlg.mode}Title`, { n: selectedRows.length }, selectedRows.length) }}</h3>
          <fieldset v-if="targets.length" class="mt-3 flex flex-col gap-1">
            <legend class="mb-1 text-faint">{{ t('channels.select.dialog.target') }}</legend>
            <label v-for="b in targets" :key="b.ref" class="flex min-h-[40px] items-center gap-2">
              <input v-model="dlg.target" type="radio" name="move-target" :value="b.ref" data-test="target" />
              <span class="text-text">{{ b.name }}</span>
              <span class="text-faint">{{ t('channels.select.dialog.entries', { n: b.count }, b.count) }}</span>
            </label>
          </fieldset>
          <p v-if="!targets.length" class="mt-3 text-muted" data-test="no-target">
            {{ t('channels.select.dialog.none', { kind: t(bouquet.kind === 'radio' ? 'channels.select.dialog.kindRadio' : 'channels.select.dialog.kindTv') }) }}
          </p>
          <div class="mt-3" data-test="new-bouquet">
            <button v-if="!fresh" type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="new-bouquet-open" @click="fresh = { name: '', plan: null, busy: false, error: '' }">{{ t('channels.select.dialog.newBouquet') }}</button>
            <div v-else class="rounded-sm border border-line-soft p-2">
              <PlanPreview v-if="fresh.plan" :plan="fresh.plan" :confirm-label="t('channels.bouquet.confirm.create')" :busy="fresh.busy" :error="fresh.error" @confirm="makeBouquet" @cancel="fresh = null">
                <p v-for="(c, n) in fresh.plan.changes" :key="n">{{ describeChange(c) }}</p>
                <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.edit.backupNote') }}</p>
              </PlanPreview>
              <form v-else class="flex flex-wrap items-end gap-2" @submit.prevent="reviewNewBouquet">
                <label class="flex flex-col gap-0.5">
                  <span class="text-faint">{{ t('channels.select.dialog.newName') }}</span>
                  <input v-model="fresh.name" type="text" maxlength="60" class="w-52 rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="new-bouquet-name" />
                </label>
                <button type="submit" class="btn-secondary" :disabled="!fresh.name.trim() || fresh.busy" data-test="new-bouquet-review">{{ t('channels.edit.review') }}</button>
                <button type="button" class="rounded-sm px-2 py-1.5 text-muted hover:bg-tile-2" @click="fresh = null">{{ t('plan.cancel') }}</button>
                <p class="w-full text-faint">{{ t('channels.select.dialog.newNote') }}</p>
                <p v-if="fresh.error" class="w-full text-warn" role="alert">{{ fresh.error }}</p>
              </form>
            </div>
          </div>
          <p class="mt-3 text-faint">{{ t('channels.select.dialog.keep') }} {{ t('channels.select.dialog.draft') }}</p>
          <p v-if="dlg.error" class="mt-2 text-warn" role="alert">{{ dlg.error }}</p>
          <div class="mt-3 flex justify-end gap-2">
            <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="dlg = null">{{ t('channels.select.dialog.back') }}</button>
            <button type="button" class="btn-primary" :disabled="!dlg.target || dlg.busy" data-test="dialog-confirm" @click="confirmDialog">
              {{ dlg.busy ? t('common.loading') : t(`channels.select.dialog.${dlg.mode}Confirm`) }}
            </button>
          </div>
        </div>

        <!-- Auf Platz: the ticked entries one after the other from a place. -->
        <form v-if="posDlg" class="rounded-sm border border-line bg-tile p-3 text-[13.5px]" data-test="pos-dialog" @submit.prevent="confirmPos">
          <h3 class="font-semibold text-text">{{ t('channels.bar.pos.title', { n: selectedRows.length }, selectedRows.length) }}</h3>
          <label class="mt-2 flex flex-col gap-0.5">
            <span class="text-faint">{{ t('channels.edit.toNumber') }}</span>
            <input v-model.number="posDlg.number" type="number" min="1" :max="channelCount" inputmode="numeric" class="w-24 rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="pos-number" />
          </label>
          <p class="mt-2 text-faint">{{ t('channels.bar.pos.note') }}</p>
          <div class="mt-3 flex justify-end gap-2">
            <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="posDlg = null">{{ t('plan.cancel') }}</button>
            <button type="submit" class="btn-primary" :disabled="!posDlg.number" data-test="pos-confirm">{{ t('channels.bar.pos.confirm') }}</button>
          </div>
        </form>

        <!-- Sortieren: a rule for the ticked entries (or the whole bouquet when it was opened from the bouquet's More). -->
        <div v-if="sortDlg" class="rounded-sm border border-line bg-tile p-3 text-[13.5px]" role="group" :aria-label="t('channels.bar.sort.title')" data-test="sort-dialog">
          <h3 class="font-semibold text-text">{{ t('channels.bar.sort.title') }}</h3>
          <p class="mt-1 text-faint">{{ t('channels.bar.sort.for', { n: selectedRows.length }, selectedRows.length) }}</p>
          <label v-for="rule in SORT_RULES" :key="rule" class="flex min-h-[40px] items-center gap-2">
            <input v-model="sortDlg.rule" type="radio" name="sort-rule" :value="rule" :data-test="`sort-${rule}`" />
            <span class="text-text">{{ t(`channels.select.sort.${rule}`) }}</span>
          </label>
          <div class="mt-3 flex justify-end gap-2">
            <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="sortDlg = null">{{ t('plan.cancel') }}</button>
            <button type="button" class="btn-primary" data-test="sort-confirm" @click="confirmSort">{{ t('channels.bar.sort.confirm') }}</button>
          </div>
        </div>

        <!-- Trennlinie: a heading between the channels, at the end of the bouquet. -->
        <form v-if="headDlg" class="rounded-sm border border-line bg-tile p-3 text-[13.5px]" data-test="heading-dialog" @submit.prevent="addMarker">
          <h3 class="font-semibold text-text">{{ t('channels.edit.addHeading') }}</h3>
          <label class="mt-2 flex flex-col gap-0.5">
            <span class="text-faint">{{ t('channels.edit.headingName') }}</span>
            <input id="new-heading" v-model="headingName" type="text" maxlength="60" class="w-full max-w-xs rounded-sm border border-line bg-field px-2 py-1.5 text-text" data-test="heading-name" />
          </label>
          <div class="mt-3 flex justify-end gap-2">
            <button type="button" class="rounded-sm px-3 py-1.5 text-muted hover:bg-tile-2" @click="headDlg = false">{{ t('plan.cancel') }}</button>
            <button type="submit" class="btn-primary" :disabled="!headingName.trim()" data-test="heading-confirm">{{ t('channels.bar.heading.confirm') }}</button>
          </div>
        </form>
      </div>

      <PlanPreview
        v-if="plan"
        :plan="plan"
        :confirm-label="t('channels.edit.apply')"
        :busy="applying"
        :error="applyError"
        @confirm="apply"
        @cancel="plan = null"
      >
        <p class="mb-1">{{ reviewIntroText }}</p>
        <ul class="flex flex-col gap-0.5">
          <li v-for="(c, n) in plan.changes" :key="n" class="flex flex-wrap items-center gap-1.5">
            <span>{{ describeChange(c) }}</span>
            <StreamBadge v-bind="badgeOf(c)" />
          </li>
        </ul>
        <p class="mt-2 text-[12.5px] text-faint">{{ t('channels.edit.backupNote') }}</p>
      </PlanPreview>
      <template v-else>
        <!-- Line 1: what is selected, and the three ways to change that. -->
        <div class="flex flex-wrap items-center gap-2 text-[13.5px]">
          <span class="text-text" aria-live="polite" data-test="select-count">{{ selectedRows.length ? t('channels.select.count', { n: selectedRows.length }, selectedRows.length) : t('channels.bar.none') }}</span>
          <span class="ms-auto flex items-center gap-1">
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="select-all" @click="tickAllShown">{{ t('channels.select.all') }}</button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="select-invert" @click="invertShown">{{ t('channels.select.invert') }}</button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-40" :disabled="!selectedRows.length" data-test="select-none" @click="ticked = new Set()">{{ t('channels.select.none') }}</button>
          </span>
        </div>
        <!-- Line 2: with a selection what can be done to it, without one how to add. -->
        <div class="mt-2 flex flex-wrap items-center gap-2" data-test="select-actions">
          <template v-if="selectedRows.length">
            <button type="button" class="btn-secondary" :disabled="!!dlg" data-test="move" @click="openDialog('move')">{{ t('channels.bar.move') }}</button>
            <button type="button" class="btn-secondary" :disabled="!!dlg" data-test="copy" @click="openDialog('copy')">{{ t('channels.bar.copy') }}</button>
            <button type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-onair hover:bg-tile-2" data-test="remove-ticked" @click="removeTicked">{{ t('channels.select.remove') }}</button>
            <DropdownMenu placement="up">
              <template #trigger>
                <button type="button" class="rounded-sm px-3 py-1.5 text-[13.5px] text-accent hover:bg-tile-2" data-test="more">{{ t('channels.select.more') }} ▾</button>
              </template>
              <template #panel="{ close }">
                <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="to-position" @click="openPos(); close()">{{ t('channels.bar.pos.item') }}</button>
                <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="to-start" @click="sendTicked('start'); close()">{{ t('channels.select.toStart') }}</button>
                <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="to-end" @click="sendTicked('end'); close()">{{ t('channels.select.toEnd') }}</button>
                <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2 disabled:opacity-40" data-test="sort-open" :disabled="selectedRows.length === 1" @click="openSort(); close()">{{ t('channels.bar.sort.item') }}</button>
                <hr class="my-1 border-line-soft" />
                <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="lock-ticked" @click="lockTicked(true); close()">{{ t('channels.select.lock') }}</button>
                <button type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2" data-test="unlock-ticked" @click="lockTicked(false); close()">{{ t('channels.select.unlock') }}</button>
                <hr class="my-1 border-line-soft" />
                <button v-for="m in INTERNET_ACTIONS" :key="m.mode" type="button" class="block w-full px-4 py-2 text-start text-[13.5px] hover:bg-tile-2 disabled:opacity-50" :disabled="!internetOk(m.mode)" :data-test="m.test" @click="openEntry(m.mode, iptvRows, tunerRows); close()">
                  {{ t(m.label) }}
                  <small class="block text-[12px] text-faint">{{ internetNote(m.mode) }}</small>
                </button>
              </template>
            </DropdownMenu>
          </template>
          <template v-else>
            <button type="button" class="btn-secondary" data-test="add-channels" @click="goFind">{{ t('channels.edit.addChannels') }}</button>
            <button type="button" class="btn-secondary" data-test="add-heading" @click="openHeading">{{ t('channels.bar.heading.item') }}</button>
            <span class="hidden text-[12.5px] text-faint [@media(pointer:fine)]:inline">{{ t('channels.bar.hint') }} {{ t('channels.select.range') }}</span>
          </template>
        </div>
        <!-- A mixed selection: say which entries a stream, type or guide change is for, and which it skips. -->
        <p v-if="mixed" class="mt-2 text-[12.5px] text-muted" data-test="mixed-note">{{ t('channels.bar.mixed', { names: whoText, skipped: skippedText }) }}</p>
        <!-- Line 3: the draft. -->
        <div class="mt-2 flex items-center gap-2">
          <span class="text-[13px]" :class="dirty ? 'text-text' : 'text-faint'" aria-live="polite" data-test="draft-state">
            {{ dirty ? t('channels.bar.draft', { n: changeCount }, changeCount) : t('channels.edit.noChanges') }}
            <template v-if="changedOthers.length"> · {{ t('channels.select.alsoChanged', { names: changedOthers.map((o) => o.bouquet.name).join(', ') }) }}</template>
          </span>
          <button type="button" class="ms-auto rounded-sm px-3 py-1.5 text-[13.5px] text-muted hover:bg-tile-2 hover:text-text" data-test="close" @click="emit('cancel')">
            {{ dirty ? t('channels.edit.discard') : t('channels.edit.close') }}
          </button>
          <button type="button" class="btn-primary" :disabled="!dirty || reviewing" data-test="review" @click="review">
            {{ reviewing ? t('common.loading') : t('channels.edit.review') }}
          </button>
        </div>
      </template>
      <p v-if="reviewError" class="mt-2 text-[13px] text-warn" role="alert">{{ reviewError }}</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import PlanPreview from '@/components/PlanPreview.vue'
import DropdownMenu from '@/components/DropdownMenu.vue'
import ChannelLogo from '@/components/guide/ChannelLogo.vue'
import { api } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import { useChannelChange } from './useChannelChange'
import StreamBadge from './StreamBadge.vue'
import AccessBadges from './AccessBadges.vue'
import ChannelLockSheet from './ChannelLockSheet.vue'
import EntryEditSheet from './EntryEditSheet.vue'
import ChannelSideSheet from './ChannelSideSheet.vue'
import { passes, type AccessFilter, type KindFilter, type OriginFilter } from '@/lib/channelFilters'
import { keysBetween, namesWithMore, placeAtEnd, placeAtNumber, sendTo, sortTicked, type DraftRow, type SortRule } from '@/lib/bouquetDraft'
import type { BouquetEntry, ChannelBouquet, ChannelChange, Plan, PlanChange } from '@/api/types'

const props = withDefaults(
  defineProps<{ bouquet: ChannelBouquet; entries: BouquetEntry[]; revision?: string; bouquets?: ChannelBouquet[]; sortAll?: boolean; startWith?: { do: 'stream' | 'lock' | 'identity'; ref: string } | null; kindFilter?: KindFilter; originFilter?: OriginFilter; accessFilter?: AccessFilter }>(),
  { bouquets: () => [], sortAll: false, startWith: null, kindFilter: 'all', originFilter: 'all', accessFilter: 'all' },
)
const emit = defineEmits<{ cancel: []; done: []; find: []; dirty: [value: boolean] }>()
const { t, locale } = useI18n()
const { planErrorMessage } = usePlanError()
const { describeChange } = useChannelChange()

type Row = DraftRow
let nextKey = 0
const original = props.entries.map((e) => ({ ref: e.ref, name: e.name, marker: e.marker }))
const rowOf = (e: BouquetEntry): Row => ({
  key: `k${nextKey++}`,
  ref: e.ref,
  name: e.name,
  marker: e.marker,
  stream: e.stream,
  source: e.source,
  vavoo: e.vavoo,
  pay: e.pay,
  locked: e.locked,
  quality: e.quality,
})
const draft = ref<Row[]>(props.entries.map(rowOf))

// The filters hide rows, they never change the draft. A heading belongs to no
// kind or origin, so it shows only without a filter.
const filtering = computed(() => props.kindFilter !== 'all' || props.originFilter !== 'all' || props.accessFilter !== 'all')
const visible = (row: Row) => !filtering.value || (!row.marker && passes({ kind: props.bouquet.kind, stream: row.stream, pay: row.pay }, props.kindFilter, props.originFilter, props.accessFilter))
// The nearest shown row above (-1) or below (1) row i, so up and down move past hidden rows.
function neighbour(i: number, dir: -1 | 1): number {
  for (let k = i + dir; k >= 0 && k < draft.value.length; k += dir) if (visible(draft.value[k])) return k
  return -1
}

const shape = (rows: Row[]) => JSON.stringify(rows.map((r) => ({ ref: r.ref, name: r.name, marker: r.marker })))
const ownDirty = computed(() => shape(draft.value) !== JSON.stringify(original))
// Other bouquets that moving or copying made part of this draft.
const others = ref<Record<string, { bouquet: ChannelBouquet; original: string; rows: Row[]; revision?: string }>>({})
const changedOthers = computed(() => Object.values(others.value).filter((o) => shape(o.rows) !== o.original))
const dirty = computed(() => ownDirty.value || changedOthers.value.length > 0)
watch(dirty, (d) => emit('dirty', d))
onBeforeUnmount(() => emit('dirty', false))
// The remote's numbers: headings aren't counted.
const numbers = computed(() => {
  let n = 0
  return draft.value.map((r) => (r.marker ? 0 : ++n))
})
const channelCount = computed(() => draft.value.filter((r) => !r.marker).length)

// --- moving, renaming, removing ------------------------------------------
// The side sheet of one entry (docs/CHANNEL_PROGRESS.md, R2) replaces the panel under the row.
const sheetKey = ref('')
const sheetIndex = computed(() => draft.value.findIndex((r) => r.key === sheetKey.value))
const sheetRow = computed(() => (sheetIndex.value >= 0 ? draft.value[sheetIndex.value] : null))
const dragging = ref<number | null>(null)

function openSheet(key: string) {
  sheetKey.value = key
}
// Stream and parental control open a dialog of the bar: the sheet makes room first.
function sheetThen(fn: (row: Row) => void) {
  const row = sheetRow.value
  sheetKey.value = ''
  if (row) fn(row)
}

function move(from: number, to: number) {
  if (to < 0 || to >= draft.value.length || from === to) return
  const list = [...draft.value]
  const [row] = list.splice(from, 1)
  list.splice(to, 0, row)
  draft.value = list
}

function dropOn(i: number) {
  if (dragging.value !== null) move(dragging.value, i)
  dragging.value = null
}

// Moves a channel to the place the remote will call `number`.
function moveToNumber(i: number, number: number) {
  const n = Math.max(1, Math.min(channelCount.value, Math.round(number || 0)))
  const row = draft.value[i]
  const rest = draft.value.filter((_, k) => k !== i)
  let seen = 0
  let at = rest.length
  for (let k = 0; k < rest.length; k++) {
    if (!rest[k].marker && ++seen === n) {
      at = k
      break
    }
  }
  draft.value = [...rest.slice(0, at), row, ...rest.slice(at)]
  sheetKey.value = ''
}

function renameRow(i: number, name: string) {
  if (!name) return
  draft.value[i] = { ...draft.value[i], name }
  sheetKey.value = ''
}

function removeRow(i: number) {
  draft.value = draft.value.filter((_, k) => k !== i)
  sheetKey.value = ''
}

// --- select mode ---------------------------------------------------------
const ticked = ref(new Set<string>())
const resultNote = ref('')
// Only ticked entries the filters show count: what is hidden is never changed by a bulk action.
const shownRows = computed(() => draft.value.filter((r) => !r.marker && visible(r)))
const selectedRows = computed(() => shownRows.value.filter((r) => ticked.value.has(r.key)))

// Shift-click ticks everything shown from the last ticked entry to this one.
let lastTicked = ''
let clicked = ''
function tick(key: string, range = false) {
  const next = new Set(ticked.value)
  if (range && lastTicked && lastTicked !== key) {
    for (const k of keysBetween(shownRows.value.map((r) => r.key), lastTicked, key)) next.add(k)
  } else if (!next.delete(key)) next.add(key)
  lastTicked = key
  ticked.value = next
}
// A click (mouse, finger or the space key) knows whether shift was held; the change that follows it is the same
// tick and is not counted twice. A change without a click (assistive technology) ticks the one entry.
function tickClick(e: MouseEvent, key: string) {
  clicked = key
  tick(key, e.shiftKey)
}
function tickChange(key: string) {
  if (clicked === key) clicked = ''
  else tick(key)
}
function tickAllShown() {
  ticked.value = new Set(shownRows.value.map((r) => r.key))
}
function invertShown() {
  ticked.value = new Set(shownRows.value.filter((r) => !ticked.value.has(r.key)).map((r) => r.key))
}
function removeTicked() {
  const gone = new Set(selectedRows.value.map((r) => r.key))
  draft.value = draft.value.filter((r) => !gone.has(r.key))
  ticked.value = new Set()
  resultNote.value = ''
}
const SORT_RULES: SortRule[] = ['az', 'za', 'hd', 'tuner', 'iptv', 'free']
// Sorts the ticked entries among their own places; the draft is the only thing that changes.
function sortTickedBy(rule: SortRule) {
  draft.value = sortTicked(draft.value, new Set(selectedRows.value.map((r) => r.key)), rule, locale.value)
  resultNote.value = t('channels.select.sortNote')
}

// --- the bar's dialogs: one panel at a time, above the bar ---------------------
const posDlg = ref<{ number: number | null } | null>(null)
const sortDlg = ref<{ rule: SortRule } | null>(null)
const headDlg = ref(false)
// Escape closes the dialog of the bar (the sheet has its own handler and goes first).
function escPanel(e: KeyboardEvent) {
  if (e.key !== 'Escape' || e.defaultPrevented || sheetRow.value || plan.value || fresh.value) return
  if (dlg.value || posDlg.value || sortDlg.value || headDlg.value || entryDlg.value || lockDlg.value) closePanels()
}
onMounted(() => document.addEventListener('keydown', escPanel))
onBeforeUnmount(() => document.removeEventListener('keydown', escPanel))
function closePanels() {
  dlg.value = null
  posDlg.value = null
  sortDlg.value = null
  headDlg.value = false
  entryDlg.value = null
  lockDlg.value = null
  resultNote.value = ''
}
function openPos() {
  closePanels()
  posDlg.value = { number: null }
}
function confirmPos() {
  const n = posDlg.value?.number
  if (!n) return
  draft.value = placeAtNumber(draft.value, new Set(selectedRows.value.map((r) => r.key)), n)
  posDlg.value = null
  resultNote.value = t('channels.bar.pos.done', { n: selectedRows.value.length, at: Math.max(1, Math.round(n)) }, selectedRows.value.length)
}
function openSort() {
  closePanels()
  sortDlg.value = { rule: 'az' }
}
function confirmSort() {
  if (!sortDlg.value) return
  sortTickedBy(sortDlg.value.rule)
  sortDlg.value = null
}
function openHeading() {
  closePanels()
  headDlg.value = true
}

// --- what the bar says about a mixed selection ----------------------------------
// Stream, service type and guide are for internet entries; a tuner channel's address belongs to the box.
const iptvRows = computed(() => selectedRows.value.filter((r) => r.stream === 'iptv'))
const tunerRows = computed(() => selectedRows.value.filter((r) => r.stream !== 'iptv'))
const mixed = computed(() => iptvRows.value.length > 0 && tunerRows.value.length > 0)
function nameList(rows: Row[]): string {
  const { shown, more } = namesWithMore(rows.map((r) => r.name))
  return more ? t('channels.bar.andMore', { names: shown.join(', '), n: more }, more) : shown.join(', ')
}
const whoText = computed(() => nameList(iptvRows.value))
const skippedText = computed(() => nameList(tunerRows.value))
// "Stream" changes one address, so it takes exactly one internet entry; type and guide take many.
const internetOk = (mode: 'edit' | 'guide' | 'type') => (mode === 'edit' ? iptvRows.value.length === 1 : iptvRows.value.length > 0)
function internetNote(mode: 'edit' | 'guide' | 'type'): string {
  if (!iptvRows.value.length) return t('channels.bar.onlyInternet')
  if (mode === 'edit' && iptvRows.value.length > 1) return t('channels.bar.oneOnly')
  return t('channels.bar.appliesTo', { names: whoText.value })
}
const INTERNET_ACTIONS = [
  { mode: 'edit' as const, label: 'channels.bar.stream', test: 'stream-ticked' },
  { mode: 'type' as const, label: 'channels.select.serviceType', test: 'type-ticked' },
  { mode: 'guide' as const, label: 'channels.select.guide', test: 'guide-ticked' },
]
function sendTicked(where: 'start' | 'end') {
  draft.value = sendTo(draft.value, new Set(selectedRows.value.map((r) => r.key)), where)
}

// --- picture and lock ---------------------------------------------------------
interface LockDialog {
  id: number
  lock: boolean
  items: { ref: string; name: string }[]
  keys: string[]
}
// Editing an entry's address, type or guide (EntryEditSheet): a plan of its
// own that works on the bouquet as the box has it, so it waits for a clean
// draft; when it is done the page reads the bouquet again.
const entryDlg = ref<{ id: number; mode: 'edit' | 'guide' | 'type' | 'identity'; items: { bouquet: string; ref: string; name: string }[]; skipped: string[] } | null>(null)
let entryId = 0
function openEntry(mode: 'edit' | 'guide' | 'type' | 'identity', rows: Row[], skipped: Row[] = []) {
  const real = rows.filter((r) => !r.marker && r.ref)
  if (!real.length) return
  closePanels()
  entryDlg.value = { id: ++entryId, mode, items: real.map((r) => ({ bouquet: props.bouquet.ref, ref: r.ref, name: r.name })), skipped: skipped.filter((r) => !r.marker).map((r) => r.name) }
}
function entryDone() {
  entryDlg.value = null
  emit('done')
}
const lockDlg = ref<LockDialog | null>(null)
let lockId = 0
// Locking writes to the box at once, in a plan of its own, and never touches the draft.
function openLock(lock: boolean, rows: Row[]) {
  const real = rows.filter((r) => !r.marker && r.ref)
  if (!real.length) return
  closePanels()
  lockDlg.value = { id: ++lockId, lock, items: real.map((r) => ({ ref: r.ref, name: r.name })), keys: real.map((r) => r.key) }
}
const lockTicked = (lock: boolean) => openLock(lock, selectedRows.value)
const lockRow = (row: Row) => openLock(!row.locked, [row])
function lockDone(lock: boolean) {
  const keys = new Set(lockDlg.value?.keys ?? [])
  const mark = (r: Row) => (keys.has(r.key) ? { ...r, locked: lock } : r)
  draft.value = draft.value.map(mark)
  for (const o of Object.values(others.value)) o.rows = o.rows.map(mark)
  resultNote.value = t(`channels.lockSheet.saved.${lock ? 'lock' : 'unlock'}`, { n: keys.size }, keys.size)
  lockDlg.value = null
}

interface Dialog {
  mode: 'move' | 'copy'
  target: string
  busy: boolean
  error: string
}
const dlg = ref<Dialog | null>(null)
// The bouquets an entry can go to: the other bouquets of the same kind.
// A bouquet made from the dialog joins the list here; the page's own list is refreshed when the draft is done.
const madeBouquets = ref<ChannelBouquet[] | null>(null)
const allBouquets = computed(() => madeBouquets.value ?? props.bouquets)
const targets = computed(() => allBouquets.value.filter((b) => b.kind === props.bouquet.kind && b.ref !== props.bouquet.ref))

// "New bouquet…": a plan of its own (one bouquet, one backup), made before it can be a target.
const fresh = ref<{ name: string; plan: Plan | null; busy: boolean; error: string } | null>(null)
async function reviewNewBouquet() {
  const f = fresh.value
  if (!f || !f.name.trim()) return
  f.busy = true
  f.error = ''
  try {
    f.plan = (await api.channels.planBouquets('create', props.bouquet.kind, '', f.name.trim())).plan
  } catch (err) {
    f.error = planErrorMessage(err)
  } finally {
    f.busy = false
  }
}
async function makeBouquet() {
  const f = fresh.value
  const d = dlg.value
  if (!f?.plan || !d) return
  f.busy = true
  f.error = ''
  try {
    const known = new Set(allBouquets.value.map((b) => b.ref))
    await api.plans.apply(f.plan.id)
    const list = (await api.channels.bouquets()).bouquets
    madeBouquets.value = list
    const made = list.find((b) => !known.has(b.ref) && b.kind === props.bouquet.kind)
    if (made) d.target = made.ref
    resultNote.value = t('channels.select.dialog.newMade', { name: made?.name ?? f.name.trim() })
    fresh.value = null
  } catch (err) {
    f.error = planErrorMessage(err) || t('channels.select.dialog.newFailed')
  } finally {
    if (fresh.value) fresh.value.busy = false
  }
}

function openDialog(mode: 'move' | 'copy') {
  closePanels()
  dlg.value = { mode, target: targets.value[0]?.ref ?? '', busy: false, error: '' }
}

async function confirmDialog() {
  const d = dlg.value
  const to = targets.value.find((b) => b.ref === d?.target)
  if (!d || !to) return
  d.busy = true
  d.error = ''
  try {
    if (!others.value[to.ref]) {
      const read = await api.channels.bouquet(to.ref)
      const rows = read.entries.map(rowOf)
      others.value = { ...others.value, [to.ref]: { bouquet: to, original: shape(rows), rows, revision: read.revision } }
    }
  } catch {
    d.busy = false
    d.error = t('channels.select.dialog.loadFailed', { bouquet: to.name })
    return
  }
  const picked = selectedRows.value
  const placed = placeAtEnd(others.value[to.ref].rows, picked, () => `k${nextKey++}`)
  others.value[to.ref].rows = placed.rows
  if (d.mode === 'move') {
    // Only what was added leaves this bouquet; a channel the target already had stays here as it is.
    draft.value = draft.value.filter((r) => !placed.addedFrom.has(r.key))
  }
  const parts = [t(d.mode === 'move' ? 'channels.select.result.moved' : 'channels.select.result.copied', { n: placed.added, bouquet: to.name }, placed.added)]
  if (placed.already) parts.push(t('channels.select.result.already', { n: placed.already, bouquet: to.name }, placed.already))
  resultNote.value = parts.join(' ')
  ticked.value = new Set()
  dlg.value = null
}

const headingName = ref('')

// "Add channels" leads to Sender finden; a draft in the making would be lost on the way.
function goFind() {
  if (dirty.value) {
    closePanels()
    resultNote.value = t('channels.bar.findDirty')
    return
  }
  emit('find')
}

function addMarker() {
  const name = headingName.value.trim()
  if (!name) return
  draft.value = [...draft.value, { key: `k${nextKey++}`, ref: '', name, marker: true, added: true }]
  headingName.value = ''
  headDlg.value = false
}

// The badge of a preview line: what the entry is, as the backend names it.
function badgeOf(c: PlanChange): { stream?: 'iptv' | 'netcast'; source?: string; vavoo?: boolean } {
  const e = (c.before ?? c.after ?? {}) as ChannelChange
  return { stream: e.stream, source: e.source, vavoo: e.vavoo }
}

// --- review and apply -----------------------------------------------------------
const plan = ref<Plan | null>(null)
const reviewIntroText = computed(() =>
  changedOthers.value.length
    ? t('channels.edit.reviewIntroMany', { bouquets: [props.bouquet, ...changedOthers.value.map((o) => o.bouquet)].map((b) => `“${b.name}”`).join(', ') })
    : t('channels.edit.reviewIntro', { bouquet: props.bouquet.name }),
)
// How many changes the draft holds: entries added, removed, moved or renamed, over every bouquet it covers.
const changeCount = computed(() => {
  const count = (rows: Row[], base: string) => {
    const was: { ref: string; name: string; marker?: boolean }[] = JSON.parse(base)
    const now = rows.map((r) => ({ ref: r.ref, name: r.name, marker: r.marker }))
    const key = (x: { ref: string; name: string; marker?: boolean }) => `${x.marker ? 'm' : 'c'}|${x.ref}|${x.name}`
    const kept = new Set(now.map(key))
    const gone = was.filter((x) => !kept.has(key(x))).length
    const wasKeys = new Set(was.map(key))
    const fresh = now.filter((x) => !wasKeys.has(key(x))).length
    // what stayed but changed place
    const stay = now.filter((x) => wasKeys.has(key(x))).map(key)
    const order = was.map(key).filter((k) => kept.has(k))
    let moved = 0
    stay.forEach((k, i) => {
      if (k !== order[i]) moved++
    })
    // A renamed entry is one change, not a removal plus an addition.
    const wasByRef = new Map(was.filter((x) => !x.marker).map((x) => [x.ref, x.name]))
    const renamed = now.filter((x) => !x.marker && wasByRef.has(x.ref) && wasByRef.get(x.ref) !== x.name).length
    return gone + fresh + moved - renamed
  }
  let n = count(draft.value, JSON.stringify(original))
  for (const o of changedOthers.value) n += count(o.rows, o.original)
  return Math.max(1, n)
})
const reviewing = ref(false)
const reviewError = ref('')
const applying = ref(false)
const applyError = ref('')

async function review() {
  reviewing.value = true
  reviewError.value = ''
  try {
    const entriesOf = (rows: Row[]) => rows.map((r) => ({ ref: r.ref, name: r.name, marker: r.marker }))
    plan.value = (
      changedOthers.value.length
        ? await api.channels.planBouquetDrafts([
            { ref: props.bouquet.ref, kind: props.bouquet.kind, entries: entriesOf(draft.value), base: props.revision },
            ...changedOthers.value.map((o) => ({ ref: o.bouquet.ref, kind: o.bouquet.kind, entries: entriesOf(o.rows), base: o.revision })),
          ])
        : await api.channels.planBouquet(props.bouquet.ref, props.bouquet.kind, entriesOf(draft.value), props.revision)
    ).plan
    applyError.value = ''
  } catch (err) {
    reviewError.value = planErrorMessage(err)
  } finally {
    reviewing.value = false
  }
}

async function apply() {
  if (!plan.value) return
  applying.value = true
  applyError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    emit('done')
  } catch (err) {
    applyError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

// The panels the bar can show above itself.
const hasPanel = computed(() => !!(dlg.value || posDlg.value || sortDlg.value || headDlg.value || entryDlg.value || lockDlg.value || resultNote.value))

// "Sort" from the bouquet's own More: every shown entry is ticked and the sort dialog is open.
onMounted(() => {
  if (props.sortAll) {
    tickAllShown()
    openSort()
  }
  // From the read-only sheet: the dialog it asked for opens on that entry, as the editor's own sheet would.
  const w = props.startWith
  const row = w && draft.value.find((r) => r.ref === w.ref && !r.marker)
  if (w && row) {
    if (w.do === 'stream') openEntry('edit', [row])
    else if (w.do === 'identity') openEntry('identity', [row])
    else lockRow(row)
  }
})
</script>
