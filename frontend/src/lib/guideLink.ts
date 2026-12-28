// A programme named in the guide's address (backend hubs.EventPath): a
// search result or a start-page view item opens its details directly.
import type { EPGEvent } from '@/api/types'

type Query = Record<string, unknown>

const one = (v: unknown): string => (Array.isArray(v) ? String(v[0] ?? '') : typeof v === 'string' ? v : '')

export function eventFromQuery(q: Query): EPGEvent | null {
  const start = Number(one(q.at))
  const ref = one(q.ref)
  const title = one(q.title)
  if (!Number.isFinite(start) || start <= 0 || !ref || !title) return null
  const duration = Number(one(q.dur))
  const id = Number(one(q.id))
  return {
    id: Number.isFinite(id) && id > 0 ? id : 0,
    start,
    duration: Number.isFinite(duration) && duration > 0 ? duration : 0,
    title,
    description: one(q.desc),
    serviceReference: ref,
    serviceName: one(q.ch),
  }
}
