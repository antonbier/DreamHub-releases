// One bulk request holds at most 200 recordings (the backend's
// maxPathsPerPlan); a longer selection would fail every bulk action with a
// generic error, so the selection itself stops there.
export const MAX_SELECTION = 200

// What "Select all" adds: the folder's recordings not yet selected, as many
// as still fit; `capped` says some were left out.
export function pickForSelectAll(filenames: string[], selected: ReadonlySet<string>, max = MAX_SELECTION): { add: string[]; capped: boolean } {
  const add: string[] = []
  let size = selected.size
  let capped = false
  for (const f of filenames) {
    if (selected.has(f)) continue
    if (size >= max) {
      capped = true
      break
    }
    add.push(f)
    size++
  }
  return { add, capped }
}
