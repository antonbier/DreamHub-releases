<!--
  Undo of a batch rename (POST /api/v1/media/rename/undo/plan; docs/RENAME_PLAN.md,
  R3). For a day after a batch rename the moves can be undone — as a plan like
  any other: this lists every recording going back to its old name, and one
  confirm does all of it, all or nothing. The server refuses when a file has
  changed since (missing, written to, the old name taken, in use); the refusal
  names those files. Self-contained like BatchRenamePreview.
-->
<template>
  <div class="rounded-sm border border-line-soft bg-bg p-3" role="group" :aria-label="t(k('title'))">
    <p class="text-[12px] text-faint">{{ t('plan.eyebrow') }}</p>

    <p v-if="busy && !items.length" class="mt-2 text-[13px] text-faint" aria-live="polite">{{ t('common.loading') }}</p>
    <template v-else-if="items.length">
      <p class="mt-2 text-[13.5px] text-text">{{ t(k('willUndo'), { n: items.length }, items.length) }}</p>
      <ul class="mt-2 flex max-h-[360px] flex-col gap-2 overflow-y-auto text-[12.5px]">
        <li v-for="it in items" :key="it.from" class="flex flex-col gap-0.5">
          <span class="break-all text-faint line-through">{{ it.before }}</span>
          <span class="break-all text-text">{{ it.after }}</span>
        </li>
      </ul>
      <p v-if="folders.length" class="mt-2 break-all text-[12px] text-faint">{{ t('media.undo.folders', { list: folders.join(', ') }) }}</p>
    </template>

    <ul v-if="problems.length" class="mt-2 flex flex-col gap-1 text-[12.5px] text-warn" role="alert">
      <li v-for="p in problems" :key="p.path + p.reason" class="break-all">
        {{ name(p.path) }} — {{ t(`media.undo.reason.${p.reason}`) }}
      </li>
    </ul>

    <p class="mt-2 text-[12px] text-faint">{{ t(k('hint')) }}</p>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <div class="mt-3 flex justify-end gap-2">
      <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" :disabled="applying" @click="$emit('cancel')">
        {{ t('plan.cancel') }}
      </button>
      <button ref="confirmButton" type="button" class="btn-primary" :disabled="!plan || busy || applying" @click="confirm">
        {{ applying ? t('plan.applying') : t('media.undo.confirm', { n: items.length }, items.length) }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import type { Plan, UndoItem, UndoProblem } from '@/api/types'

const props = defineProps<{ id: number; kind?: 'rename' | 'move' }>()
// A move has its own words for title, the count and the hint; the rest is shared.
const k = (key: 'title' | 'willUndo' | 'hint') => (props.kind === 'move' ? `media.undo.move.${key}` : `media.undo.${key}`)
const emit = defineEmits<{ cancel: []; done: [count: number] }>()

const { t } = useI18n()
const { planErrorMessage } = usePlanError()

const items = ref<UndoItem[]>([])
const folders = ref<string[]>([])
const problems = ref<UndoProblem[]>([])
const plan = ref<Plan | null>(null)
const busy = ref(false)
const applying = ref(false)
const error = ref('')

const name = (p: string) => p.split('/').pop() ?? p

async function load() {
  busy.value = true
  error.value = ''
  problems.value = []
  plan.value = null
  try {
    const res = await api.media.undoPlan(props.id)
    items.value = res.items
    folders.value = res.folders ?? []
    plan.value = res.plan
  } catch (err) {
    error.value = planErrorMessage(err)
    const list = err instanceof ApiError ? (err.details as unknown as { problems?: UndoProblem[] } | undefined)?.problems : undefined
    problems.value = list ?? []
  } finally {
    busy.value = false
  }
}

async function confirm() {
  if (!plan.value) return
  applying.value = true
  error.value = ''
  try {
    await api.plans.apply(plan.value.id)
    emit('done', items.value.length)
  } catch (err) {
    error.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}

const confirmButton = ref<HTMLButtonElement | null>(null)
onMounted(async () => {
  await load()
  confirmButton.value?.focus()
})
</script>
