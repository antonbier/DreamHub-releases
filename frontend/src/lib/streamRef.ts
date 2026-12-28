// The reference a hand-made stream ("My streams", "A single stream") will carry
// in a bouquet, built the way the backend builds it (iptv.StreamRef) and shown
// live in the "Advanced" part of the form. The two must agree to the letter:
// 4097:0:19:283D:3FB:1:C00000:0:0:0:<address, with % and : escaped>:<name>.
// Netcast's own types (8193, 8739) are not offered.

export type StreamType = 4097 | 1
export const streamTypes: StreamType[] = [4097, 1]

export function escapeStreamUrl(url: string): string {
  return url.replace(/%/g, '%25').replace(/:/g, '%3a')
}

// The identity part: the type, and with a DVB channel of the box (its reference,
// "1:0:19:283D:3FB:1:C00000:0:0:0:") its identity, so the box shows that
// channel's guide. '' when the guide is not a DVB service.
export function streamIdent(type: StreamType, guideRef = ''): string {
  if (!guideRef) return `${type}:0:1:0:0:0:0:0:0:0`
  const parts = guideRef.split(':')
  if (parts.length < 10 || parts[0] !== '1' || parts[1] !== '0') return ''
  const ident = parts.slice(1, 10)
  if (ident.some((f) => f === '' || f.length > 8 || /[^0-9a-fA-F]/.test(f))) return ''
  return `${type}:${ident.join(':')}`
}

export function streamReference(type: StreamType, guideRef: string, url: string, name: string): string {
  const ident = streamIdent(type, guideRef)
  return ident ? `${ident}:${escapeStreamUrl(url)}:${name}` : ''
}
