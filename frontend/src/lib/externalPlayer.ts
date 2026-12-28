// Opening a channel in an external player (docs/PLAN_LIVE_TV.md, L3): a
// .m3u that points straight at the box's stream port, the way OpenWebif's
// stream.m3u does. DreamHub is not in the path — no ticket, no relay — so
// it only works where the viewer's device reaches the box itself.
import type { BoxInfo } from '@/api/types'

const STREAM_PORT = '8001'

export const LOOPBACK = /^(localhost|127(\.\d+){3}|\[::1\])$/i

// boxStreamHost is the address a viewer's player reaches the box at, or ''
// when it is not known. A box DreamHub runs on is opened at the page's own
// host. Another box is known by its WebControl address, which only an
// administrator sees — for everybody else there is no honest answer.
// Loopback never counts: it would be the viewer's own machine.
export function boxStreamHost(box: Pick<BoxInfo, 'full' | 'url'> | undefined, pageHost: string): string {
  if (!box) return ''
  let host = ''
  if (box.full) host = pageHost
  else if (box.url) {
    try {
      host = new URL(box.url).hostname
    } catch {
      host = ''
    }
  }
  return !host || LOOPBACK.test(host) ? '' : host
}

// isBoxChannel: a service the box's stream port can serve — a tuner channel
// ("1:0:19:…", "1:0:1:…"). An internet entry ("4097:…", "5001:…", with its
// address and perhaps a login inside the reference) is not: the port cannot
// stream it, and its reference must not end up in a downloaded file.
export function isBoxChannel(serviceReference: string): boolean {
  return /^1:0:[0-9a-f]+:/i.test(serviceReference)
}

// channelStreamUrl is the box's own stream of a service. enigma2 wants the
// reference with its trailing colon, colons left as they are.
export function channelStreamUrl(host: string, serviceReference: string): string {
  const ref = serviceReference.endsWith(':') ? serviceReference : `${serviceReference}:`
  return `http://${host}:${STREAM_PORT}/${ref}`
}

// channelPlaylist is the .m3u text: one entry, named for the player's title.
export function channelPlaylist(url: string, name: string): string {
  const title = name.replace(/[\r\n,]+/g, ' ').trim()
  return `#EXTM3U\n#EXTINF:-1,${title}\n${url}\n`
}

// playlistFileName makes a safe file name out of a channel name.
export function playlistFileName(name: string): string {
  const base = name.replace(/[^\p{L}\p{N}]+/gu, '_').replace(/^_+|_+$/g, '')
  return `${base || 'channel'}.m3u`
}

// downloadPlaylist hands the .m3u to the browser; the system opens it with
// whatever player is set up for playlists.
export function downloadPlaylist(url: string, name: string) {
  const blob = new Blob([channelPlaylist(url, name)], { type: 'audio/x-mpegurl' })
  const href = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = href
  a.download = playlistFileName(name)
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(href), 10_000)
}

// slowDecoderReason: why HD stutters. Over a page that is not a secure
// context the browser has no WebCodecs, so H.264 goes through WebAssembly
// whatever the browser is; that is the case worth telling apart.
export function slowDecoderReason(env: { secureContext: boolean; webCodecs: boolean } | null): 'insecure' | 'slow' {
  return env && !env.secureContext && !env.webCodecs ? 'insecure' : 'slow'
}
