// Device presets for the Playlist provider type (docs/archive/IPTV_PLAN.md, "Types"). A preset only
// fills in the playlist address from a host; the Playlist type does the rest.
//
// Paths shipped, and where they come from:
//  - Tvheadend: `/playlist/channels.m3u` on the web interface (default port 9981), as the
//    Tvheadend playlist export is used in the Arch Linux wiki's Tvheadend page.
//  - HDHomeRun: `/lineup.m3u`, one of the three channel-list endpoints (lineup.json, .xml,
//    .m3u) of SiliconDust's HTTP Development Guide.
// Not shipped: SAT>IP. A server announces its list in its UPnP device description
// (`satip:X_SATIPM3U`), there is no fixed path, and DreamHub does not search the LAN. A
// person pastes the address the device gives.
// Not shipped: a Tvheadend XMLTV address; no documentation for one was found.

export type PresetKind = 'tvheadend' | 'hdhomerun'

const PRESET_PORT: Record<PresetKind, string> = { tvheadend: '9981', hdhomerun: '' }
const PRESET_PATH: Record<PresetKind, string> = { tvheadend: '/playlist/channels.m3u', hdhomerun: '/lineup.m3u' }

export const presetKinds: PresetKind[] = ['tvheadend', 'hdhomerun']

/**
 * The playlist address for a device, or '' when the host is empty or not a plain host name or
 * address (optionally with a port). A pasted address, path or login is refused, so a preset
 * can never carry anything the person did not see.
 */
export function presetAddress(kind: PresetKind, hostInput: string): string {
  const raw = hostInput.trim().replace(/^https?:\/\//i, '').replace(/\/+$/, '')
  const m = /^([A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?|\[[0-9A-Fa-f:]+\])(?::(\d{1,5}))?$/.exec(raw)
  if (!m) return ''
  const port = m[3] ?? PRESET_PORT[kind]
  if (port && Number(port) > 65535) return ''
  return `http://${m[1]}${port ? `:${port}` : ''}${PRESET_PATH[kind]}`
}
