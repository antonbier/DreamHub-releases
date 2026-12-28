// An internet channel (docs/archive/NETCAST_PLAN.md, N2) is a bouquet entry that
// enigma2 plays through its own player instead of a tuner: a 4097 (or 8193)
// reference with a stream address, or one of Netcast's placeholders. It has no
// tuner, so it cannot be recorded. Mirrors backend iptv.StreamKind.
export function isInternetChannel(ref: string): boolean {
  const parts = ref.split(':')
  if (parts.length < 11) return false
  const tail = parts[10].toLowerCase()
  // a type 1 reference is one only when it carries a stream address (My streams, service type 1)
  if (parts[0] === '1') return tail.includes('%3a//') || tail.includes('://')
  if (parts[0] !== '4097' && parts[0] !== '8193') return false
  if (tail === '') return false
  // a recording played from the disk is not an internet channel
  return !(tail.startsWith('/') || tail.startsWith('%2f') || tail.startsWith('file%3a'))
}
