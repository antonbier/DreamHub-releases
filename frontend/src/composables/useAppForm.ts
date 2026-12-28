// Text for the install form (docs/APPSHUB_PLAN.md, App12): compose issues
// and notes, field labels, elevated items and plan errors, in the reader's
// language. The backend sends stable codes; the English message it also
// sends is only the fallback for a code this file doesn't know.
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api/client'
import { usePlanError } from '@/composables/usePlanError'
import type { AppField, ComposeIssue, ElevatedItem } from '@/api/types'

// Plan error codes whose server message names the specifics (which port,
// how much memory, which image); it is appended to the translated sentence.
const DETAIL_CODES = new Set(['port_in_use', 'insufficient_memory', 'disk_full', 'image_not_found', 'arch_incompatible', 'install_refused'])

// Keys whose hint says only that DreamHub can't pass them on.
const CANT_PASS = new Set(['security_opt', 'sysctls', 'ulimits', 'shm_size', 'tmpfs', 'read_only', 'cpus', 'cpu_shares', 'cpuset', 'mem_reservation', 'devices_cgroup_rules', 'stop_signal', 'runtime', 'mac_address'])
// Keys that share another key's hint.
const HINT_ALIAS: Record<string, string> = { dns: 'network', dns_search: 'network', extra_hosts: 'network', configs: 'secrets' }

// Why a `bad_value` was refused: the backend's English message ends in the reason, the code is the same for all.
const BAD_VALUE_REASONS: Array<[RegExp, string]> = [
  [/must be a list( or a mapping)?$/, 'list'],
  [/must be true or false$/, 'bool'],
  [/must be a mapping$/, 'mapping'],
  [/must be a single value$/, 'single'],
  [/is written twice$/, 'twice'],
  [/must be text or a mapping$|an entry must be text or a mapping$/, 'entry'],
]
export function badValueReason(message: string | undefined): string {
  const m = (message ?? '').trim()
  return BAD_VALUE_REASONS.find(([re]) => re.test(m))?.[1] ?? ''
}

export function useAppForm() {
  const { t, te } = useI18n()
  const { planErrorMessage } = usePlanError()

  // `from` is the add tab the text came from: on the image-name tab nothing was pasted as a file.
  function issueText(i: ComposeIssue, from?: string): string {
    // A file that isn't a mapping at all (an image name pasted into the
    // compose box) has no key to name.
    const why = i.code === 'bad_value' && i.key ? badValueReason(i.message) : ''
    const key = i.code === 'bad_value' && !i.key && !i.service ? 'apps.compose.issue.not_a_file' : why ? 'apps.compose.issue.bad_value_reason' : `apps.compose.issue.${i.code}`
    if (!te(key)) return i.message
    let where = i.service ? t('apps.compose.inService', { service: i.service }) : from === 'image' ? t('apps.compose.inImageName') : t('apps.compose.inFile')
    if (i.line) where += `, ${t('apps.compose.line', { line: i.line })}`
    let hint = ''
    if (i.code === 'unsupported_key') {
      const k = i.key ?? ''
      const h = HINT_ALIAS[k] ?? (CANT_PASS.has(k) ? 'cantPass' : k)
      hint = t(te(`apps.compose.hint.${h}`) ? `apps.compose.hint.${h}` : 'apps.compose.hint.default')
    }
    let reason = ''
    if (i.code === 'mount_refused' && i.detail && te(`apps.compose.mountReason.${i.detail}`)) reason = t(`apps.compose.mountReason.${i.detail}`)
    return t(key, {
      why: why ? t(`apps.compose.badReason.${why}`) : '',
      key: i.key ?? '',
      detail: i.detail ?? '',
      where,
      reason,
      hint,
      plain: '${NAME}',
      withDefault: '${NAME:-default}',
    })
  }

  function fieldLabel(f: AppField): string {
    if (f.label !== f.name) return f.label
    const key = `apps.form.field.${f.name}.label`
    return te(key) ? t(key) : f.label
  }

  function fieldDescription(f: AppField): string {
    if (f.description) return f.description
    const key = `apps.form.field.${f.name}.description`
    return te(key) ? t(key) : ''
  }

  function elevatedText(e: ElevatedItem): string {
    const text = t(`apps.form.elevated.${e.kind}`, { value: e.value ?? '' })
    return e.service ? `${text} (${t('apps.form.inService', { service: e.service })})` : text
  }

  // What a failed plan or parse call says, plus the compose issues it carries.
  function failure(err: unknown): { message: string; issues: ComposeIssue[]; elevated: ElevatedItem[] } {
    let message = planErrorMessage(err)
    let issues: ComposeIssue[] = []
    let elevated: ElevatedItem[] = []
    if (err instanceof ApiError) {
      const details = err.details as unknown as { issues?: ComposeIssue[]; elevated?: ElevatedItem[] } | undefined
      issues = details?.issues ?? []
      elevated = details?.elevated ?? []
      if (DETAIL_CODES.has(err.code) && err.message) message += ` (${err.message})`
    }
    return { message, issues, elevated }
  }

  return { issueText, fieldLabel, fieldDescription, elevatedText, failure }
}
