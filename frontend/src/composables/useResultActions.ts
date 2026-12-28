// The direct actions on a search hit (docs/archive/PLAN_SEARCH_UX.md, D5), for the
// popup and the page of all results: *Watch* opens a page, *Play* zaps the
// TV (as on the Netcast page, not a stored change), and everything that
// changes something — *Record*, *Request* — first shows its preview and
// waits for the confirmation (PRINCIPLES.md). Nothing runs from the search
// directly.
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { usePlanError } from '@/composables/usePlanError'
import type { Permission, Plan, SearchAction } from '@/api/types'

export interface PendingChange {
  kind: 'record' | 'request'
  plan: Plan
  title: string
  busy: boolean
  error?: string
}

/** The actions of a hit this profile may use (a request needs its permission). */
export function usableActions(actions: SearchAction[] | undefined, can: (p: Permission) => boolean): SearchAction[] {
  return (actions ?? []).filter((a) => a.id !== 'request' || can('library.request'))
}

export function useResultActions(navigate: (path: string) => void) {
  const { t } = useI18n()
  const { can } = useAuth()
  const { planErrorMessage } = usePlanError()
  const pending = ref<PendingChange | null>(null)
  const message = ref('')
  const failed = ref(false)
  /** Which row's preview is open (its key), so the popup draws it under that row. */
  const pendingRow = ref('')

  async function run(rowKey: string, title: string, a: SearchAction) {
    failed.value = false
    message.value = ''
    pending.value = null
    try {
      if (a.path) {
        navigate(a.path)
      } else if (a.id === 'record' && a.params) {
        const res = await api.timerPlan(a.params as Parameters<typeof api.timerPlan>[0])
        pending.value = { kind: 'record', plan: res.plan, title, busy: false }
        pendingRow.value = rowKey
      } else if (a.id === 'request' && a.params) {
        const res = await api.library.requestPlan(a.params as Parameters<typeof api.library.requestPlan>[0])
        pending.value = { kind: 'request', plan: res.plan, title, busy: false }
        pendingRow.value = rowKey
      } else if (a.id === 'play' && a.ref) {
        await api.control.zap(a.ref)
        message.value = t('search.played', { name: title })
      }
    } catch (err) {
      failed.value = true
      message.value = a.id === 'play' ? t('search.playFailed', { name: title }) : planErrorMessage(err)
    }
  }

  async function confirm() {
    const p = pending.value
    if (!p) return
    p.busy = true
    try {
      await api.plans.apply(p.plan.id)
      message.value = t(p.kind === 'record' ? 'search.recorded' : 'search.requested', { name: p.title })
      pending.value = null
    } catch (err) {
      pending.value = { ...p, busy: false, error: planErrorMessage(err) }
    }
  }

  function cancel() {
    pending.value = null
  }

  return { pending, pendingRow, message, failed, run, confirm, cancel, can, usableActions: (a?: SearchAction[]) => usableActions(a, can) }
}
