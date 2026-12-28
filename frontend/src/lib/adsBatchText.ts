// The one line over a batch ad detection: what has been checked, what failed,
// what was skipped. Nothing is said about "checked 0" when nothing finished.

export interface AdsBatchCounts {
  done: number
  active: number
  failed: number
  total: number
  skipped: number
}

type Translate = (key: string, named?: Record<string, unknown>, plural?: number) => string

export function adsBatchText(t: Translate, c: AdsBatchCounts, waiting?: string): string {
  const parts: string[] = []
  if (c.active > 0) {
    parts.push(t('media.ads.batchRunning', { done: c.done, total: c.total }))
    if (waiting) parts.push(waiting)
  } else if (c.done > 0) {
    parts.push(t('media.ads.batchDone', { count: c.done }, c.done))
  }
  if (c.failed > 0) parts.push(t('media.ads.batchFailed', { count: c.failed }, c.failed))
  if (c.skipped > 0) parts.push(t('media.ads.batchSkipped', { count: c.skipped }, c.skipped))
  return parts.join(' · ')
}
