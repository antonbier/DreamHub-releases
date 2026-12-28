<!--
  The inline preview every mutating action shows before anything happens
  (PRINCIPLES.md, "Preview and confirm"; DESIGN.md, "Preview dialog"): an
  eyebrow saying nothing has changed yet, the caller's own summary of the
  change (default slot), the plan's warnings in `warn`, then exactly one
  primary (confirm) and one secondary (cancel) action. Inline rather than a
  modal, like DiscoveryHub's recommendation cards — the row it belongs to
  already has the room.
-->
<template>
  <div class="rounded-sm border border-line-soft bg-bg p-3" role="group" :aria-label="t('plan.eyebrow')" @keydown.esc.stop="emit('cancel')">
    <p class="mb-1.5 text-[12px] text-faint">{{ t('plan.eyebrow') }}</p>
    <div class="text-[13.5px] text-text"><slot /></div>
    <ul v-if="plan.warnings.length > 0" class="mt-2 flex flex-col gap-1 text-[12.5px] text-warn">
      <li v-for="(w, i) in plan.warnings" :key="i">{{ describe(w) }}</li>
    </ul>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>
    <div class="mt-3 flex justify-end gap-2">
      <button
        ref="cancelButton"
        type="button"
        class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field"
        :disabled="busy"
        @click="emit('cancel')"
      >
        {{ t('plan.cancel') }}
      </button>
      <button
        ref="confirmButton"
        type="button"
        class="rounded-sm px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60"
        :class="danger ? 'bg-onair' : 'bg-accent'"
        :disabled="busy"
        @click="emit('confirm')"
      >
        {{ busy ? t('plan.applying') : confirmLabel }}
      </button>
    </div>
  </div>
</template>

<script lang="ts">
// The previews on screen, oldest first (see the Escape handling below).
const openPreviews: symbol[] = []
</script>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProblem } from '@/composables/useProblem'
import type { Plan } from '@/api/types'

const props = defineProps<{
  plan: Plan
  confirmLabel: string
  busy?: boolean
  error?: string
  // A destructive change (deleting): the confirm button uses `onair`.
  danger?: boolean
}>()
const emit = defineEmits<{ confirm: []; cancel: [] }>()

const { t } = useI18n()
const { describe } = useProblem()

// DESIGN.md: dialogs focus their primary action on open — except a
// destructive one, where a stray Enter must not delete: Cancel gets the focus.
const confirmButton = ref<HTMLButtonElement | null>(null)
const cancelButton = ref<HTMLButtonElement | null>(null)

// Esc also closes the newest preview when the focus is elsewhere (a toolbar
// button, the page body): the keydown above only fires from inside. Only the
// newest one answers, so several open previews close one at a time, and
// anything that handled Escape itself (a dialog, a menu) is left alone.
const me = Symbol('plan-preview')
function onDocumentEscape(e: KeyboardEvent) {
  if (e.key !== 'Escape' || e.defaultPrevented || openPreviews[openPreviews.length - 1] !== me) return
  e.preventDefault()
  emit('cancel')
}
onMounted(() => {
  openPreviews.push(me)
  document.addEventListener('keydown', onDocumentEscape)
  ;(props.danger ? cancelButton : confirmButton).value?.focus()
})
onBeforeUnmount(() => {
  document.removeEventListener('keydown', onDocumentEscape)
  const i = openPreviews.indexOf(me)
  if (i >= 0) openPreviews.splice(i, 1)
})
</script>
