// What the shared library screens (src/components/library/) show: a film,
// series, season or episode of a Plex or a Jellyfin / Emby server. Plex's
// item is the shape — `ratingKey` is the server's id for the item in both
// (Jellyfin's `id`), `show` is a series, `thumb`/`art`/`logo` are what the
// source's picture call takes (Plex: a path; Jellyfin: the id of the item
// whose picture to show).
import type { JellyfinItem, JellyfinMedia, PlexItem, PlexMedia } from '@/api/types'

export type LibrarySource = 'plex' | 'jellyfin'
export type LibraryItem = PlexItem

function fromJellyfinMedia(m: JellyfinMedia): PlexMedia {
  return {
    container: m.container,
    videoCodec: m.videoCodec,
    audioCodec: m.audioCodec,
    audioChannels: m.audioChannels,
    videoResolution: m.videoResolution,
    bitrate: m.bitrate,
  }
}

/** A Jellyfin / Emby item in the shape the shared screens use. */
export function fromJellyfin(it: JellyfinItem): LibraryItem {
  return {
    ratingKey: it.id,
    type: it.type === 'series' ? 'show' : it.type,
    title: it.title,
    showKey: it.seriesId,
    seasonKey: it.seasonId,
    showTitle: it.seriesTitle,
    seasonTitle: it.seasonTitle,
    index: it.index,
    parentIndex: it.parentIndex,
    year: it.year,
    summary: it.summary,
    thumb: it.thumbId,
    art: it.artId,
    logo: it.logoId,
    genres: it.genres,
    rating: it.rating,
    contentRating: it.contentRating,
    duration: it.duration,
    viewCount: it.viewCount,
    viewOffset: it.viewOffset,
    lastViewedAt: it.lastViewedAt,
    leafCount: it.leafCount,
    viewedLeafCount: it.viewedLeafCount,
    childCount: it.childCount,
    addedAt: it.addedAt,
    aired: it.aired,
    media: it.media?.map(fromJellyfinMedia),
    watched: it.watched,
  }
}
