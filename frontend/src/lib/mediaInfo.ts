// How the tracks of a file (GET /media/info) are shown in a row: short,
// technical and the same in every language (codec names, sizes, channel layouts).
import type { MediaInfo, MediaStream } from '@/api/types'
import { formatPosition } from '@/lib/format'

// The container as people know it, from ffprobe's list of format names.
export function containerName(name: string | undefined): string {
  const n = (name ?? '').toLowerCase()
  if (!n) return ''
  if (n.includes('matroska')) return 'Matroska'
  if (n.includes('mp4')) return 'MP4'
  if (n.includes('mpegts')) return 'MPEG-TS'
  if (n.includes('avi')) return 'AVI'
  return n.split(',')[0]
}

export function channelLayout(channels: number | undefined): string {
  switch (channels) {
    case 1:
      return 'mono'
    case 2:
      return 'stereo'
    case 6:
      return '5.1'
    case 8:
      return '7.1'
    case undefined:
    case 0:
      return ''
    default:
      return `${channels} ch`
  }
}

export function videoLine(s: MediaStream): string {
  return [s.width && s.height ? `${s.width}×${s.height}` : '', s.codec ?? ''].filter(Boolean).join(' ')
}

export function audioLine(s: MediaStream): string {
  return [s.language ?? '', s.codec ?? '', channelLayout(s.channels)].filter(Boolean).join(' ')
}

// One line for the file as a whole: length, container, bit rate.
export function summaryLine(info: MediaInfo, locale: string): string {
  const mbit = info.bitRate ? `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(info.bitRate / 1_000_000)} Mbit/s` : ''
  return [info.duration ? formatPosition(info.duration) : '', containerName(info.container), mbit].filter(Boolean).join(' · ')
}
