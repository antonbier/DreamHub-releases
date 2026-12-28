// The name of a new bouquet against the bouquets that exist. The box adds
// " (TV)" or " (Radio)" to whatever name it is given, so a bouquet that has the
// typed name, with or without that ending, is in the way (case ignored).
// Shared by the Bouquets tab and the folder's bouquet panel.
export function bouquetNameClash(bouquets: { name: string }[], typed: string, kind: 'tv' | 'radio'): boolean {
  const name = typed.trim().toLowerCase()
  if (name === '') return false
  const full = `${name} (${kind === 'radio' ? 'radio' : 'tv'})`
  return bouquets.some((b) => {
    const n = b.name.toLowerCase()
    return n === name || n === full
  })
}

// What kind a set of channels is: radio only when every one is radio.
export function kindOf(channels: { radio?: boolean }[]): 'tv' | 'radio' {
  return channels.length > 0 && channels.every((c) => c.radio) ? 'radio' : 'tv'
}
