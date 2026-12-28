<!--
  The one renderer for an extension's widgets — process extensions
  (docs/archive/EXTENSIONHUB_PLAN.md) and declarative ones
  (docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md, schema 4) alike. It draws
  the twelve fixed shapes and nothing else; an unknown type is skipped, so a
  newer extension on an older DreamHub shows less, not something broken.

  Everything a widget carries came from an extension, a device or a webhook:
  it is shown with {{ }} as plain text only — no v-html, no links. Buttons and
  toggles do not act: they emit `press` with an action id and the parent runs
  the usual preview-and-confirm (PlanPreview). `readonly` (the start-page
  tile) turns them into plain state.

  Layout: logical properties only (RTL); `columns` 1-3 for the grid, one
  column on narrow screens; sections are small headings.
-->
<template>
  <div class="flex flex-col gap-3">
    <section v-for="(group, gi) in groups" :key="gi" class="flex flex-col gap-2">
      <h3 v-if="group.section" class="text-[12.5px] font-semibold text-faint">{{ group.section }}</h3>
      <div class="grid gap-3" :class="gridClass">
        <template v-for="(w, i) in group.widgets" :key="i">
          <!-- status -->
          <div v-if="w.type === 'status'" class="flex items-center gap-2 text-[13.5px]" :class="w.stale && 'opacity-70'">
            <span class="h-2 w-2 shrink-0 rounded-full" :class="toneDot(w.tone)" />
            <span class="text-muted">{{ w.label }}</span>
            <span class="ms-auto min-w-0 break-words font-medium text-text">{{ w.value || dash }}</span>
            <Stale :w="w" />
          </div>

          <!-- value -->
          <div v-else-if="w.type === 'value'" :class="w.stale && 'opacity-70'">
            <p class="text-[12.5px] text-muted">{{ w.label }}</p>
            <p class="flex items-baseline gap-1 break-words text-[26px] font-semibold leading-tight text-text tabular-nums">
              <span>{{ w.value || dash }}</span>
              <span v-if="w.unit && w.value" class="text-[14px] font-normal text-muted">{{ w.unit }}</span>
              <span v-if="w.trend" class="text-[14px] text-muted" :aria-label="t('extensions.widgets.trend.' + w.trend)">{{ trendMark(w.trend) }}</span>
            </p>
            <Stale :w="w" />
          </div>

          <!-- meter -->
          <div v-else-if="w.type === 'meter'" :class="w.stale && 'opacity-70'">
            <div class="flex items-baseline justify-between gap-2 text-[12.5px] text-muted">
              <span>{{ w.label }}</span>
              <span>{{ w.current }}{{ w.unit }} / {{ w.max }}{{ w.unit }}</span>
            </div>
            <div class="mt-1 h-1.5 overflow-hidden rounded-full bg-tile-2" role="meter" :aria-valuemin="w.min ?? 0" :aria-valuemax="w.max" :aria-valuenow="w.current ?? 0" :aria-label="w.label">
              <div class="h-full rounded-full bg-accent" :style="{ width: meterPercent(w) + '%' }" />
            </div>
            <Stale :w="w" />
          </div>

          <!-- list -->
          <div v-else-if="w.type === 'list'" class="col-span-full" :class="w.stale && 'opacity-70'">
            <p v-if="w.label" class="mb-0.5 text-[12px] text-faint">{{ w.label }}</p>
            <ul class="flex flex-col gap-1">
              <li v-for="(row, j) in w.rows" :key="j" class="flex items-center gap-2 text-[13px]">
                <Icon v-if="row.icon" :name="row.icon" :size="14" class="shrink-0 text-faint" />
                <span class="text-muted">{{ row.label }}</span>
                <span class="ms-auto min-w-0 break-words text-text">{{ row.value }}</span>
              </li>
            </ul>
            <Stale :w="w" />
          </div>

          <!-- toggle -->
          <div v-else-if="w.type === 'toggle'" class="flex items-center gap-3 text-[13.5px]" :class="w.stale && 'opacity-70'">
            <span class="text-muted">{{ w.label }}</span>
            <span class="ms-auto text-text">{{ stateText(w) }}</span>
            <button
              v-if="!readonly"
              type="button"
              role="switch"
              :aria-checked="w.checked === undefined ? 'mixed' : w.checked"
              :aria-label="w.label"
              class="relative h-5 w-9 shrink-0 rounded-full border border-line transition-colors disabled:opacity-50"
              :class="w.checked ? 'bg-accent' : 'bg-tile-2'"
              :disabled="busy || !w.actionId"
              @click="w.actionId && emit('press', w.actionId)"
            >
              <span class="absolute top-0.5 h-3.5 w-3.5 rounded-full bg-text transition-all" :class="w.checked ? 'inset-e-0.5' : 'inset-s-0.5'" />
            </button>
            <Stale :w="w" />
          </div>

          <!-- buttons -->
          <div v-else-if="w.type === 'buttons'" class="col-span-full flex flex-wrap gap-2">
            <button v-for="b in w.buttons" :key="b.actionId" type="button" class="btn-secondary btn-sm" :disabled="busy || readonly" @click="emit('press', b.actionId)">
              {{ b.label || b.actionId }}
            </button>
          </div>

          <!-- action (process extensions and declarative) -->
          <div v-else-if="w.type === 'action'">
            <button v-if="w.actionId" type="button" class="btn-secondary btn-sm" :disabled="busy || readonly" @click="emit('press', w.actionId)">
              {{ w.buttonLabel || w.label }}
            </button>
          </div>

          <!-- table -->
          <div v-else-if="w.type === 'table'" class="col-span-full min-w-0" :class="w.stale && 'opacity-70'">
            <p v-if="w.label" class="mb-0.5 text-[12px] text-faint">{{ w.label }}</p>
            <div class="overflow-x-auto">
              <table class="w-full text-[13px]">
                <thead>
                  <tr>
                    <th v-for="(h, j) in w.head" :key="j" scope="col" class="px-2 py-1 text-start font-semibold text-faint">{{ h }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(row, r) in w.body" :key="r" class="border-t border-line">
                    <td v-for="(cell, c) in row" :key="c" class="break-words px-2 py-1 text-start text-text">{{ cell || dash }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <Stale :w="w" />
          </div>

          <!-- chips -->
          <div v-else-if="w.type === 'chips'" class="col-span-full" :class="w.stale && 'opacity-70'">
            <p v-if="w.label" class="mb-0.5 text-[12px] text-faint">{{ w.label }}</p>
            <ul class="flex flex-wrap gap-1.5">
              <li v-for="(c, j) in w.chips" :key="j" class="flex max-w-full items-center gap-1.5 rounded-full border border-line bg-tile-2 px-2.5 py-0.5 text-[12.5px]">
                <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="toneDot(c.tone)" />
                <span class="text-muted">{{ c.label }}</span>
                <span class="min-w-0 break-words text-text">{{ c.value || dash }}</span>
              </li>
            </ul>
            <Stale :w="w" />
          </div>

          <!-- text: a paragraph, no markup, no links -->
          <div v-else-if="w.type === 'text'" class="col-span-full" :class="w.stale && 'opacity-70'">
            <p v-if="w.label" class="mb-0.5 text-[12px] text-faint">{{ w.label }}</p>
            <p class="break-words text-[13px] text-text">{{ w.text }}</p>
            <Stale :w="w" />
          </div>

          <!-- qr -->
          <div v-else-if="w.type === 'qr'" class="flex flex-col items-start gap-1">
            <p v-if="w.label" class="text-[12px] text-faint">{{ w.label }}</p>
            <QrImage :text="w.text ?? ''" :alt="t('extensions.widgets.qrAlt', { label: w.label || t('extensions.widgets.qr') })" />
          </div>

          <!-- timeline -->
          <div v-else-if="w.type === 'timeline'" class="col-span-full">
            <p v-if="w.label" class="mb-0.5 text-[12px] text-faint">{{ w.label }}</p>
            <p v-if="!w.entries || w.entries.length === 0" class="text-[12.5px] text-faint">{{ t('extensions.widgets.timelineEmpty') }}</p>
            <ol v-else class="flex flex-col gap-1">
              <li v-for="(e, j) in w.entries" :key="j" class="flex items-baseline gap-2 text-[13px]">
                <time :datetime="e.at" class="shrink-0 text-[12px] text-faint tabular-nums">{{ when(e.at) }}</time>
                <span class="text-muted">{{ e.label }}</span>
                <span v-if="e.value" class="ms-auto min-w-0 break-words text-text">{{ e.value }}</span>
              </li>
            </ol>
          </div>
        </template>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, defineComponent, h } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/Icon.vue'
import QrImage from '@/components/extensions/QrImage.vue'
import { formatMoment } from '@/lib/format'
import type { ExtensionWidget } from '@/api/types'

const props = defineProps<{
  widgets: ExtensionWidget[]
  columns?: number
  readonly?: boolean
  busy?: boolean
  timeZone?: string
}>()
const emit = defineEmits<{ press: [actionId: string] }>()
const { t, locale } = useI18n()

const dash = '–'
// Types this build can draw. Anything else is skipped.
const KNOWN = new Set(['status', 'meter', 'list', 'action', 'value', 'toggle', 'buttons', 'table', 'chips', 'text', 'qr', 'timeline'])

// Consecutive widgets with the same section share a heading.
const groups = computed(() => {
  const out: { section: string; widgets: ExtensionWidget[] }[] = []
  for (const w of props.widgets) {
    if (!KNOWN.has(w.type)) continue
    const section = w.section ?? ''
    const last = out[out.length - 1]
    if (last && last.section === section) last.widgets.push(w)
    else out.push({ section, widgets: [w] })
  }
  return out
})

const gridClass = computed(() => {
  const n = Math.min(3, Math.max(1, props.columns ?? 1))
  return ['grid-cols-1', 'grid-cols-2 below-sm:grid-cols-1', 'grid-cols-3 below-md:grid-cols-2 below-sm:grid-cols-1'][n - 1]
})

function toneDot(tone?: string) {
  if (tone === 'good') return 'bg-ok'
  if (tone === 'warn') return 'bg-warn'
  if (tone === 'bad') return 'bg-onair'
  return 'bg-faint'
}

function meterPercent(w: ExtensionWidget): number {
  const min = w.min ?? 0
  if (w.max === undefined || w.max <= min) return 0
  return Math.max(0, Math.min(100, (100 * ((w.current ?? 0) - min)) / (w.max - min)))
}

function trendMark(trend: string) {
  return trend === 'up' ? '↑' : trend === 'down' ? '↓' : '→'
}

function stateText(w: ExtensionWidget) {
  if (w.checked === undefined) return t('extensions.widgets.unknown')
  return w.checked ? t('extensions.widgets.on') : t('extensions.widgets.off')
}

function when(at: string) {
  return formatMoment(new Date(at), 'dateTimeShort', locale.value, props.timeZone)
}

// "as of 5 minutes ago" for a widget whose source cannot be read now.
const Stale = defineComponent({
  props: { w: { type: Object as () => ExtensionWidget, required: true } },
  setup(p) {
    return () => {
      if (!p.w.stale) return null
      const age = p.w.age ?? 0
      const rtf = new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' })
      const rel = age < 90 ? rtf.format(-Math.max(1, age), 'second') : age < 5400 ? rtf.format(-Math.round(age / 60), 'minute') : age < 129600 ? rtf.format(-Math.round(age / 3600), 'hour') : rtf.format(-Math.round(age / 86400), 'day')
      return h('p', { class: 'mt-0.5 text-[12px] text-faint', role: 'status' }, age > 0 ? t('extensions.widgets.stale', { when: rel }) : t('extensions.widgets.unreachable'))
    }
  },
})
</script>
