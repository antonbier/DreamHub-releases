// Turns a failed plan/apply call into a user-facing message. Codes are
// translated under error.plan; a refusal by the box itself (box_rejected)
// also carries the box's own explanation — already in the box's OSD
// language — which is shown as-is after the translated sentence, since it
// usually names the clashing timer.
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'
import { useFriendlyError } from './useFriendlyError'

export function usePlanError() {
  const { t, locale } = useI18n()
  const { friendly } = useFriendlyError()

  function planErrorMessage(err: unknown): string {
    const code = err instanceof ApiError ? err.code : 'network_error'
    const details = err instanceof ApiError ? (err.details as Record<string, unknown> | undefined) : undefined
    // MediaHub's file errors live under error.media; "in use" says why.
    const keys = [`error.plan.${code}`, `error.media.${code}`]
    if (code === 'media_in_use' && typeof details?.reason === 'string') keys.unshift(`error.media.media_in_use_${details.reason}`)
    // A refused timer says which field and why ({"end": {"code": "timer.inPast"}}):
    // that reason, when there is a sentence for it, beats "the details are invalid".
    let params: Record<string, unknown> = {}
    if (code === 'validation_failed' && details) {
      for (const field of Object.values(details)) {
        const fc = (field as { code?: unknown } | null)?.code
        if (typeof fc === 'string' && fc.startsWith('timer.')) {
          keys.unshift(`error.plan.field_${fc.replace('.', '_')}`)
          params = (field as { params?: Record<string, unknown> }).params ?? {}
          break
        }
      }
    }
    // A failed rollback names the channels it could not confirm back.
    if (Array.isArray(details?.channels)) {
      params = { channels: new Intl.ListFormat(locale.value, { style: 'long', type: 'conjunction' }).format(details.channels.map(String)) }
    }
    // Unknown to the plan/media texts: the everyday sentence for it.
    let message = friendly(err).text
    for (const key of keys) {
      const translated = t(key, params)
      if (translated !== key) {
        message = translated
        break
      }
    }
    const boxText = details?.boxText
    if (typeof boxText === 'string' && boxText !== '') {
      message += ' ' + t('error.plan.boxSays', { text: boxText })
    }
    return message
  }

  return { planErrorMessage }
}
