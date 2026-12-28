// DreamHub as a source of the search (docs/archive/PLAN_SEARCH_UX.md, S2): the words
// a page, a setting, a help topic or an app is found by. Pure helpers; the
// composable useDreamHubSearch loads what they run over.
import { fold, queryWords } from '@/lib/searchAreas'
import type { HelpGuide } from '@/api/types'

/** Every query word is in the text (case and accent blind). */
export function matchesAll(text: string, q: string): boolean {
  const words = queryWords(q)
  if (words.length === 0) return false
  const f = fold(text)
  return words.every((w) => f.includes(w))
}

/** Markdown reduced to the words a person reads (the help search's own rule). */
export function plainText(md: string): string {
  return md
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/<[^>]+>/g, ' ')
    .replace(/[`*_>#|~-]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

export interface HelpHit {
  id: string
  title: string
  chapter: string
  /** 0: the title matches, 1: only the text does. */
  rank: 0 | 1
}

/** Help topics for a query: title matches first, then topics that only mention it. */
export function helpHits(guide: HelpGuide | null, q: string, limit = 8): HelpHit[] {
  if (!guide || queryWords(q).length === 0) return []
  const out: HelpHit[] = []
  for (const c of guide.chapters) {
    for (const s of c.sections) {
      if (matchesAll(`${s.title} ${c.title}`, q)) out.push({ id: s.id, title: s.title, chapter: c.title, rank: 0 })
      else if (fold(q.trim()).length >= 3 && matchesAll(plainText(s.body), q)) out.push({ id: s.id, title: s.title, chapter: c.title, rank: 1 })
    }
  }
  return out.sort((a, b) => a.rank - b.rank).slice(0, limit)
}
