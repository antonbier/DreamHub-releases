// The notes of the change history are written by the backend in English ("Deleted bouquet "X"",
// `"Free TV": 3 moved, 1 removed`). The screen says them in the language of the interface: each
// known sentence is recognised and said again from the texts; an unknown one is shown as it is.
// Names inside are quoted the way Go's %q writes them.
type T = (key: string, params?: Record<string, unknown>, plural?: number) => string

const Q = '"((?:[^"\\\\]|\\\\.)*)"'
const unq = (s: string) => s.replace(/\\(["\\])/g, '$1')
const WORDS = ['moved', 'added', 'removed', 'changed'] as const

function words(text: string, t: T): string | null {
  if (text === 'no changes') return t('channels.history.note.noChanges')
  const out: string[] = []
  for (const part of text.split(', ')) {
    const m = /^(\d+) (moved|added|removed|changed)$/.exec(part)
    if (!m || !WORDS.includes(m[2] as (typeof WORDS)[number])) return null
    out.push(t(`channels.history.note.${m[2]}`, { n: Number(m[1]) }, Number(m[1])))
  }
  return out.join(', ')
}

export function historyNote(summary: string, t: T): string {
  let m: RegExpExecArray | null
  const rules: [RegExp, (m: RegExpExecArray) => string | null][] = [
    [new RegExp(`^Created bouquet ${Q}$`), (m) => t('channels.history.note.create', { name: unq(m[1]) })],
    [new RegExp(`^Renamed bouquet ${Q} to ${Q}$`), (m) => t('channels.history.note.rename', { from: unq(m[1]), to: unq(m[2]) })],
    [new RegExp(`^Deleted bouquet ${Q}$`), (m) => t('channels.history.note.delete', { name: unq(m[1]) })],
    [/^Changed (\d+) internet entries$/, (m) => t('channels.history.note.entries', { n: Number(m[1]) }, Number(m[1]))],
    [new RegExp(`^Changed the internet entry ${Q} of bouquet ${Q}$`), (m) => t('channels.history.note.entry', { name: unq(m[1]), bouquet: unq(m[2]) })],
    [new RegExp(`^Compared bouquet ${Q} with its list: (\\d+) changes$`), (m) => t('channels.history.note.compared', { name: unq(m[1]), n: Number(m[2]) }, Number(m[2]))],
    [new RegExp(`^Added (\\d+) internet channel\\(s\\) to bouquet ${Q}$`), (m) => t('channels.history.note.addedTo', { n: Number(m[1]), name: unq(m[2]) }, Number(m[1]))],
    [new RegExp(`^Imported (\\d+) channel\\(s\\) into bouquet ${Q}$`), (m) => t('channels.history.note.imported', { n: Number(m[1]), name: unq(m[2]) }, Number(m[1]))],
    [new RegExp(`^Copied (\\d+) bouquet\\(s\\) from box ${Q}$`), (m) => t('channels.history.note.copied', { n: Number(m[1]), box: unq(m[2]) }, Number(m[1]))],
    [/^Restored the channel list from (.+)$/, (m) => t('channels.history.note.restoredFile', { file: m[1] })],
    [/^Restored the bouquets as of (\d{4}-\d{2}-\d{2} \d{2}:\d{2}): (.+)$/, (m) => {
      const w = words(m[2], t)
      return w === null ? null : t('channels.history.note.restoredAt', { when: m[1], words: w })
    }],
    [/^(Locked|Unlocked) (\d+) channels$/, (m) => t(`channels.history.note.${m[1] === 'Locked' ? 'locked' : 'unlocked'}`, { n: Number(m[2]) }, Number(m[2]))],
    [new RegExp(`^((?:${Q}(?:, )?)+): (.+)$`), (m) => {
      const w = words(m[m.length - 1], t)
      if (w === null) return null
      const names = [...m[1].matchAll(new RegExp(Q, 'g'))].map((x) => `${t('channels.history.note.quoteOpen')}${unq(x[1])}${t('channels.history.note.quoteClose')}`).join(', ')
      return t('channels.history.note.draft', { names, words: w })
    }],
  ]
  for (const [re, say] of rules) {
    m = re.exec(summary)
    if (m) {
      const out = say(m)
      if (out !== null) return out
    }
  }
  return summary
}
