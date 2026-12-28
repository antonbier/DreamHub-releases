// The box's own web interface (WebControl, port 80) for a page DreamHub only
// links to — the AutoTimer plugin's editor (decision D3). It is plain http
// even when DreamHub is opened over https: WebControl has no secure port.
// The box DreamHub runs on is reached at the page's own host; another box
// (or the box of a DreamHub on a server) at its WebControl address, which
// only an administrator sees. Unknown or loopback: '' — no link.
import type { BoxInfo } from '@/api/types'
import { LOOPBACK } from '@/lib/externalPlayer'

// A page host that is the box itself: an IP address, localhost, a *.local
// name or a single label. Anything else (dreamhub.example.org) is a reverse
// proxy in front of DreamHub, which does not carry the box's port 80.
const DIRECT_HOST = /^(\d{1,3}(\.\d{1,3}){3}|\[[0-9a-f:]+\]|[^.]+|.+\.local)$/i

// lanAddress is the box's own address in the home network ("192.168.1.50:8765",
// from /api/v1/health); it replaces a proxy's host name for a box DreamHub runs on.
export function boxWebUrl(box: Pick<BoxInfo, 'full' | 'url'> | undefined, pageHost: string, path: string, lanAddress = ''): string {
  if (!box) return ''
  let origin = ''
  if (box.full) {
    const lanHost = lanAddress.replace(/:\d+$/, '')
    origin = `http://${DIRECT_HOST.test(pageHost) || !lanHost ? pageHost : lanHost}`
  }
  if (!box.full && box.url) {
    try {
      const u = new URL(box.url)
      origin = u.protocol === 'http:' || u.protocol === 'https:' ? u.origin : ''
    } catch {
      origin = ''
    }
  }
  if (!origin || LOOPBACK.test(new URL(origin).hostname)) return ''
  return origin + path
}
