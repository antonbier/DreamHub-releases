// One line for a step of an extension action, shared by the create plan (the
// steps of every action) and the plan of pressing an action (the exact step
// that will run). Texts that come from the manifest are returned as they are:
// the caller prints them as plain text.
export interface StepLike {
  kind?: string
  method?: string
  host?: string
  path?: string
  mac?: string
  broadcast?: string
  seconds?: number
  text?: string
}

type T = (key: string, params?: Record<string, unknown>) => string

export function stepLine(s: StepLike, t: T): string {
  switch (s.kind) {
    case 'http':
      return t('extensions.plan.step.http', { method: s.method ?? 'GET', where: (s.host ?? '') + (s.path ?? '') })
    case 'wol':
      return t(s.broadcast ? 'extensions.plan.step.wolVia' : 'extensions.plan.step.wol', { mac: s.mac ?? '', broadcast: s.broadcast ?? '' })
    case 'wait':
      return t('extensions.plan.step.wait', { seconds: s.seconds ?? 0 })
    default:
      return t('extensions.plan.step.notify', { text: s.text ?? '' })
  }
}
