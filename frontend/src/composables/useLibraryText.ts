// Texts the library screens show about an item, shared by the card, row,
// dialog (src/components/library/) and Plex's dashboard tile. The texts come
// from the source's own namespace (`plex.*`, `jellyfin.*`), so each can word
// them for its server; the pictures from the source's own picture call.
import { useI18n } from 'vue-i18n'
import type { PlexMedia } from '@/api/types'
import type { LibraryItem, LibrarySource } from '@/lib/library'

type PosterKind = 'primary' | 'backdrop' | 'logo'

export function useLibraryText(source: LibrarySource = 'plex') {
  const { t: translate, locale } = useI18n()
  // The source's own wording: `plex.watched`, `jellyfin.watched` ...
  const t = (key: string, ...args: unknown[]) => (translate as (k: string, ...a: unknown[]) => string)(`${source}.${key}`, ...args)

  // What PosterImage takes to show one of an item's pictures.
  function image(ref: string | undefined, kind: PosterKind, width: 120 | 240 | 360 | 720 | 1280) {
    return source === 'plex' ? { plex: ref, plexWidth: width } : { jellyfin: ref, jellyfinKind: kind, plexWidth: width }
  }

  function minutes(ms?: number): string {
    return ms ? t('minutes', { n: Math.round(ms / 60000) }) : ''
  }

  // "S02E05" for an episode.
  function episodeCode(it: LibraryItem): string {
    const pad = (n?: number) => String(n ?? 0).padStart(2, '0')
    return `S${pad(it.parentIndex)}E${pad(it.index)}`
  }

  // The secondary line: year · genres · length for a film, seasons and how
  // many episodes are seen for a series, "Dark · S01E02" for an episode.
  function details(it: LibraryItem): string {
    switch (it.type) {
      case 'show':
        return [
          it.year ? String(it.year) : '',
          it.childCount ? t('seasons', { n: it.childCount }, it.childCount) : '',
          it.leafCount ? t('episodesSeen', { seen: it.viewedLeafCount ?? 0, total: it.leafCount }) : '',
        ]
          .filter(Boolean)
          .join(' · ')
      case 'episode':
        return [it.showTitle, episodeCode(it), minutes(it.duration)].filter(Boolean).join(' · ')
      default:
        return [it.year ? String(it.year) : '', it.genres?.slice(0, 2).join(', '), minutes(it.duration)].filter(Boolean).join(' · ')
    }
  }

  // Started but not finished: 0–1 of the way, else null.
  function progress(it: LibraryItem): number | null {
    if (!it.viewOffset || !it.duration || it.watched) return null
    return Math.min(1, it.viewOffset / it.duration)
  }

  // "MKV · H.264 1080p · AC3 5.1" — what the box's player has to decode.
  function formats(m?: PlexMedia): string {
    if (!m) return ''
    const codec = (c?: string) => (c ? ({ h264: 'H.264', hevc: 'HEVC', mpeg2video: 'MPEG-2', mpeg4: 'MPEG-4' } as Record<string, string>)[c] ?? c.toUpperCase() : '')
    const res = m.videoResolution ? (/^\d+$/.test(m.videoResolution) ? `${m.videoResolution}p` : m.videoResolution.toUpperCase()) : ''
    const channels = m.audioChannels ? ({ 1: '1.0', 2: '2.0', 6: '5.1', 8: '7.1' } as Record<number, string>)[m.audioChannels] ?? `${m.audioChannels}ch` : ''
    return [m.container?.toUpperCase(), [codec(m.videoCodec), res].filter(Boolean).join(' '), [m.audioCodec?.toUpperCase(), channels].filter(Boolean).join(' ')]
      .filter(Boolean)
      .join(' · ')
  }

  function rating(r?: number): string {
    return r ? new Intl.NumberFormat(locale.value, { maximumFractionDigits: 1, minimumFractionDigits: 1 }).format(r) : ''
  }

  function title(it: LibraryItem): string {
    return it.type === 'episode' ? `${it.showTitle} · ${episodeCode(it)} · ${it.title}` : it.title
  }

  return { t, image, minutes, episodeCode, details, progress, formats, rating, title }
}

// Plex's own wording, for the places that only know Plex.
export const usePlexText = () => useLibraryText('plex')
