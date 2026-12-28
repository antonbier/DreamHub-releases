// The guide grid of one folder: a time grid over a few hours, one row per
// channel. Positions are fractions of the window, so the grid keeps its
// shape at any width; CSS places them with logical properties (RTL-ready).

export const GRID_HOURS = 4

export interface GridItem {
  title: string
  start: number
  end: number
}

export const hourOf = (sec: number) => Math.floor(sec / 3600) * 3600

// Where a programme sits in the window, in percent; null when it is outside.
export function placeInWindow(p: GridItem, from: number, to: number): { start: number; width: number } | null {
  if (p.end <= from || p.start >= to || to <= from) return null
  const total = to - from
  const s = Math.max(p.start, from)
  const e = Math.min(p.end, to)
  return { start: ((s - from) / total) * 100, width: Math.max(((e - s) / total) * 100, 1) }
}

// The full hours inside the window, with their place for the time axis.
export function hourMarks(from: number, to: number): { at: number; percent: number }[] {
  const out: { at: number; percent: number }[] = []
  for (let s = Math.ceil(from / 3600) * 3600; s < to; s += 3600) out.push({ at: s, percent: ((s - from) / (to - from)) * 100 })
  return out
}

// Where "now" falls in the window, or null when it does not.
export function nowPlace(now: number, from: number, to: number): number | null {
  return now < from || now > to ? null : ((now - from) / (to - from)) * 100
}

// Runs fn over items with at most `limit` in flight; a failure of one does not
// stop the others (that channel simply has no guide in the grid).
export async function inBatches<T>(items: T[], limit: number, fn: (x: T) => Promise<void>): Promise<void> {
  let next = 0
  const worker = async () => {
    while (next < items.length) {
      const x = items[next++]
      try {
        await fn(x)
      } catch {
        /* no guide for this one */
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker))
}
