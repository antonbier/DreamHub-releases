// Mirrors backend/internal/hub, /internal/status and /internal/settings JSON
// shapes. Kept hand-written and small rather than generated — see
// ../../README.md for why (no build-time dependency on the Go backend).

export type StatusLevel = 'available' | 'degraded' | 'unavailable'

export interface Problem {
  code: string
  params?: Record<string, unknown>
  fix?: string
  fixParams?: Record<string, unknown>
}

export interface NavItem {
  id: string
  kind: 'core' | 'hub'
  name?: string
  label: string
  icon: string
  path: string
  status?: StatusLevel
  problems?: Problem[]
}

export interface NavSection {
  id: string
  label?: string
  items: NavItem[]
}

export interface NavBox {
  id: string
  // DreamHub runs on that box; otherwise only its web interface is used.
  full: boolean
  capabilities: string[]
}

export interface Navigation {
  labels: 'descriptive' | 'hub'
  sections: NavSection[]
  box?: NavBox
}

export type SettingType = 'string' | 'bool' | 'int' | 'enum' | 'timezone' | 'secret' | 'password'
export type SettingScope = 'global' | 'user'

export interface SettingField {
  key: string
  type: SettingType
  scope: SettingScope
  label: string
  default: unknown
  options?: string[]
  min?: number
  max?: number
  minLength?: number
  // Edited by a panel of its own (or by nobody), not the generic form.
  hidden?: boolean
  value: unknown
  hasValue: boolean
  isDefault: boolean
}

export interface SettingSection {
  id: string
  label: string
  // The settings tab it shows on (src/lib/settingsTabs.ts).
  tab: string
  fields: SettingField[]
}

export interface SettingsView {
  sections: SettingSection[]
}

export interface HealthInfo {
  status: string
  version: string
  time: string // RFC3339, UTC
  // The box's own IANA zone (e.g. "Europe/Berlin"), derived from
  // /etc/localtime; empty if it couldn't be resolved. Backs the per-user
  // "box" display-zone mode (ROADMAP.md, "Time zones").
  serverTimeZone: string
  // This DreamHub's address as a phone on the LAN reaches it: a loopback
  // host (the page opened on the box or server itself) swapped for the LAN address.
  address?: string
  // This machine's own address in the home network (host:port, an IP);
  // empty when unknown. Differs from `address` behind a reverse proxy.
  lanAddress?: string
}

// What a profile may do (backend/internal/perm).
export type Permission =
  | 'watch'
  | 'control'
  | 'plex.use'
  | 'jellyfin.use'
  | 'discovery'
  | 'timers.plan'
  | 'timers.manage'
  | 'recordings.manage'
  | 'iptv.adult'
  | 'library.request'
  | 'settings.global'
  | 'system'
  | 'profiles'
  | 'channels.manage'
  | 'automation.manage'
  | 'extensions.manage'
  | 'assistant.use'

// 'user' is the viewer role ("Zuschauer").
export type Role = 'admin' | 'user'

// GET /api/v1/whoami.
export interface WhoAmI {
  id: number
  username: string
  role: Role
  color: string
  hasPin: boolean
  permissions: Permission[]
  // Whether this household picks profiles at all.
  profiles: boolean
  // DreamHub runs as the container image (Unraid, Docker): no self-update, no Docker tab.
  container?: boolean
  // The profile sees the simple view (docs/SIMPLEVIEW_PLAN.md): a display choice, not a permission.
  simple?: boolean
}

// backend/internal/profile.Profile.
export interface Profile {
  id: number
  name: string
  role: Role
  color: string
  hasPin: boolean
  // The admin's per-profile switches (perm.Switchable): on/off.
  overrides: Partial<Record<Permission, boolean>>
  permissions: Permission[]
  // The boxes the profile may use; empty means all.
  boxes: string[]
  simple?: boolean
}

// GET /api/v1/profiles — the picker.
export interface ProfileList {
  profiles: Profile[]
  pickerNeeded: boolean
  current: number
  colors: string[]
}

// The fields to create or change; pin "" removes the PIN.
export interface ProfileInput {
  name?: string
  role?: Role
  color?: string
  pin?: string
  overrides?: Partial<Record<Permission, boolean>>
  boxes?: string[]
  simple?: boolean
}

// GET /api/v1/boxes (docs/MULTIDEVICE_PLAN.md, M3). The address and login
// name come for an administrator only; the password never.
export interface BoxInfo {
  id: string
  name: string
  color: string
  // DreamHub runs on this box ("Full"); every other box is Basic.
  full: boolean
  online: boolean
  // The caller's profile may use it (an administrator also sees the rest).
  allowed: boolean
  url?: string
  username?: string
  hasPassword?: boolean
  // The DreamHub on that box has paired with this one (M6); the rest is
  // for administrators.
  paired?: boolean
  peer?: BoxPeer
  peerUrl?: string
  streamBase?: string
  capabilities?: string[]
  // A way to switch this box on is set up (M9); the details are for
  // administrators.
  wake?: boolean
  wakeMethod?: '' | 'wol' | 'extension'
  wakeMac?: string
  wakeExt?: string
  wakeAction?: string
}

// Whether a DreamHub runs next to the box at an address (it answers without
// a login): the form then offers pairing.
export interface BoxDetected {
  found: boolean
  version?: string
  api?: number
  deviceName?: string
  pairing?: boolean
  compat?: 'ok' | 'box_too_old' | 'hub_too_old'
}

// What the paired DreamHub answered: ok, unreachable or revoked, and the
// version handshake (ok, box_too_old, hub_too_old).
export interface BoxPeer {
  state: 'ok' | 'unreachable' | 'revoked'
  version?: string
  deviceName?: string
  compat?: 'ok' | 'box_too_old' | 'hub_too_old'
}

// POST /api/v1/peer/code — the pairing code this box shows.
export interface PairingCode {
  code: string
  expiresAt: string
  onTv: boolean
}

export interface BoxInput {
  name?: string
  color?: string
  url?: string
  username?: string
  password?: string
  streamBase?: string
  wakeMethod?: '' | 'wol' | 'extension'
  wakeMac?: string
  wakeExt?: string
  wakeAction?: string
}

// POST /api/v1/boxes/{id}/wake — Wake-on-LAN is sent at once; an extension's
// action comes back as a plan to confirm.
export interface BoxWakeResult {
  sent?: boolean
  plan?: Plan
}

// GET /api/v1/boxes/overview — one line per box for the dashboard's strip.
export interface BoxStatus {
  id: string
  online: boolean
  standby?: boolean
  service?: string
  recording?: boolean
}

// backend/internal/webcontrol.Frontend / .DeviceInfo.
export interface Frontend {
  name: string
  model: string
}

export interface DeviceInfo {
  enigmaVersion: string
  imageVersion: string
  webifVersion: string
  deviceName: string
  frontends: Frontend[]
}

// A field-level validation error from a rejected PATCH /api/v1/settings —
// backend/internal/settings.FieldError.
export interface FieldError {
  code: string
  params?: Record<string, unknown>
}

// backend/internal/hub.Requirement.
export interface Requirement {
  connector?: string
  capability?: string
  hub?: string
  optional?: boolean
}

// backend/internal/hub.Status — the diagnostics view from GET /api/v1/hubs
// (every hub the user may see, including disabled ones).
export interface HubStatus {
  id: string
  name: string
  label: string
  icon: string
  path: string
  group: string
  role: 'admin' | 'user'
  enabled: boolean
  status: StatusLevel
  problems: Problem[]
  requires: Requirement[]
}

// backend/internal/hubs.TimerView (webcontrol.Timer plus what TimerHub
// derives), as returned by GET /api/v1/timers.
export interface Timer {
  serviceReference: string
  serviceName: string
  name: string
  description: string
  begin: number // Unix seconds, UTC, includes margin
  end: number
  disabled: boolean
  // Enigma2's timer state: 0 waiting, 1 about to start, 2 recording, 3 ended
  // (a disabled timer is reported as 3).
  state: number
  justPlay: boolean
  eventId: number
  tags: string
  repeated: number
  // "0" nothing, "1" standby, "2" deep standby, "3" automatic; as the box reports it.
  afterEvent?: string
  // The folder it records into ("None" or absent: the box's own).
  location?: string
  // Who created it, read from its tags; absent when unknown.
  source?: 'serienrecorder' | 'autotimer'
  // Likely clashes with another timer on this box's tuners (an estimate —
  // the box has the final word when a timer is saved).
  conflict: boolean
  // The other conflicting timers whose time overlaps this one, as
  // "Name (Channel)".
  conflictWith?: string[]
  // This profile may delete or switch off the timer: admins every one,
  // viewers those they made through DreamHub.
  mayChange: boolean
}

// backend/internal/autotimer — the optional AutoTimer plugin, read-only.
export interface AutoTimerService {
  serviceReference: string
  serviceName: string
}
export interface AutoTimer {
  id: number
  name: string
  match: string
  enabled: boolean
  services: AutoTimerService[]
}
export type AutoTimers = { installed: false } | { installed: true; autoTimers: AutoTimer[]; editorPath: string }
export interface SimulatedTimer {
  serviceReference: string
  serviceName: string
  name: string
  begin: number
  end: number
  autoTimerName: string
}

// backend/internal/hubs.MovieView, as returned by GET /api/v1/media/movies.
export interface Movie {
  serviceReference: string
  title: string
  description: string
  descriptionExtended: string
  serviceName: string
  time: number // Unix seconds, UTC
  length: string // MM:SS, as WebControl reports it
  filename: string
  fileSize: number
  isRecording: boolean
  // What the file is: a Dreambox recording (.ts), an ordinary video file DreamHub
  // can move (.mp4, .mkv; `format` says which) or anything else. Absent in older
  // answers: then isRecording decides.
  kind?: 'recording' | 'video' | 'other'
  format?: string
  // Cover art already next to the recording on the box (another plugin's),
  // served by GET /api/v1/media/cover; only known when DreamHub runs on the box.
  cover?: boolean
  backdrop?: boolean
  // The box is writing ("recording") or playing it right now; no file
  // actions until it's done.
  inUse?: 'recording' | 'playing'
  // The last ad detection's summary, when the recording was analysed.
  ads?: AdSummary
  // Far shorter than the programme it was announced as (from the .eit); scheduled is that length in seconds.
  short?: boolean
  scheduled?: number
  // Where the box's player stopped, seconds from the start (worth taking up again).
  resume?: number
}

// backend/internal/hubs.adSummary — what the list shows of an analysis.
export interface AdSummary {
  blocks: number
  seconds: number
  uncertain?: number
  // The breaks were cut out of the recording.
  trimmed?: boolean
  // The breaks were written into the recording's own cut list.
  marked?: boolean
}

// backend/internal/adscan.Result, from GET /api/v1/media/adscan?path=.
// Times are seconds from the recording's start.
export interface AdScanResult {
  duration: number
  blocks: { start: number; end: number; uncertain?: boolean }[]
  probes: number
  weakLogo?: boolean
  learned?: boolean
  // The breaks were cut out; duration is the new length.
  trimmed?: boolean
  /** After a cut: the original could not be moved to the trash and is at this path. */
  originalKept?: string
  // The breaks were written into the recording's own cut list — nothing
  // removed, but the box's own remote can jump past them.
  marked?: boolean
}

// backend/internal/api.jobView — a background job (GET /api/v1/jobs, and
// "event: job" on the event stream). message/error are i18n keys.
export type JobState = 'queued' | 'running' | 'waiting' | 'done' | 'failed' | 'canceled'
export interface Job {
  id: number
  kind: string
  key?: string
  ownerId: number
  state: JobState
  done: number
  total: number
  message?: string
  messageParams?: Record<string, unknown>
  error?: string
  createdAt: string
  startedAt?: string
  finishedAt?: string
}

// backend/internal/hubs.list — one folder of recordings, GET /api/v1/media/movies?dir=.
export interface MediaFolder {
  dir: string // absolute, trailing slash
  root: string
  parent?: string // absent at the root
  subfolders: { path: string; name: string }[]
  movies: Movie[]
  // File operations (rename, trash) only work when DreamHub runs on the box.
  fileOps: { available: boolean; reason?: string }
  // Whether "Detect ads" can run here (FFmpeg on the box, or mock mode).
  adScan?: boolean
}

// backend/internal/hubs.Suggestion — a proposed name; nothing changes
// until it goes through the normal rename preview.
export type SuggestionSource = 'metadata' | 'tmdb' | 'ai'
export interface NameSuggestion {
  name: string
  source: SuggestionSource
  kind?: 'movie' | 'tv'
}

// backend/internal/connector.Report (subset), GET /api/v1/connectors.
export interface ConnectorState {
  id: string
  state: 'ok' | 'not_configured' | 'unreachable' | 'not_implemented' | 'not_installed'
}

// backend/internal/recfs.TrashItem.
export interface TrashItem {
  path: string // the ".ts.trash" file, or ".mp4.trash" / ".mkv.trash" for an ordinary video file
  originalPath: string
  title: string
  size: number // bytes, all of its files
  kind?: 'recording' | 'video'
  format?: string
  modified: string // RFC 3339, UTC
}

// backend/internal/hubs.Disk, as returned by GET /api/v1/media/disk.
export interface Disk {
  model: string
  capacityText: string
  freeText: string
  usedPercent?: number
}

// backend/internal/webcontrol.Service, as returned by
// GET /api/v1/guide/bouquets and used as ChannelSchedule.serviceReference.
export interface Bouquet {
  serviceReference: string
  serviceName: string
}

// backend/internal/webcontrol.EPGEvent, embedded in ChannelSchedule.
// GET /api/v1/deviceinfo/signal: SNR and AGC in percent; snrDb only with a
// real dB reading from the box, agc only when the box reports a strength.
export interface TunerSignal {
  snr: number
  agc?: number
  ber: number
  snrDb?: number
}

// GET /api/v1/boxsettings and friends (backend/internal/boxsettings): the
// receiver's own setup menus, read only.
export interface BoxSettingSection {
  key: string
  title: string // the box's language
  group?: 'tree' // a part of the config tree (a Dreambox's plugin walks it), not a setup menu
  menu?: string // the menu it is listed under (a box with a config tree only; empty = the box's own list)
  count: number
  hiddenByLevel: number
}

export interface BoxSettingsOverview {
  available: boolean
  reason?: 'plugin' | 'unsupported' // why not: a Dreambox whose DreamHub plugin has no settings route yet, or no way at all
  writes: boolean
  boxLevel?: number // 0 simple, 1 advanced, 2 expert; -1 unknown
  boxLevelName?: string
  sections: BoxSettingSection[]
}

export type BoxSettingKind = 'choice' | 'bool' | 'number' | 'text' | 'multichoice' | 'readonly' | 'heading'
export type BoxSettingRisk = 'A' | 'B'
export type BoxSettingRiskCategory =
  | 'output'
  | 'access'
  | 'tuner'
  | 'parental'
  | 'power'
  | 'sideeffects'
  | 'storage'
  | 'streaming'
  | 'hardware'

export interface BoxSettingCompareRow {
  id: string
  category: string
  sectionKey: string
  item: BoxSetting
  from: unknown
  fromText: string
}

export interface BoxSettingEverydayGroup {
  category: string
  items: { id: string; sectionKey: string; item: BoxSetting }[]
}

export interface BoxSetting {
  path: string
  label: string // the box's own text
  kind: BoxSettingKind
  value: boolean | number | string | number[] | null
  choices?: { value: string; label: string }[]
  level: number // 0 simple, 1 advanced, 2 expert
  levelKnown: boolean
  guiRestart?: boolean
  tree?: boolean // from the config tree: the label is the key name, a restart need unknown
  state?: boolean // looks like state the box keeps itself (last channel, a counter)
  risk?: BoxSettingRisk
  riskCategory?: BoxSettingRiskCategory
  secret?: boolean
  isSet?: boolean
  help?: string // the box's own description, English
}

// POST /api/v1/boxsettings/plan: one line of the preview (Plan.changes[].before / .after).
export interface BoxSettingChange {
  section: string
  path: string
  label: string
  value: BoxSetting['value']
  valueLabel?: string
  risk?: BoxSettingRisk
  riskCategory?: BoxSettingRiskCategory
  guiRestart?: boolean
}

export interface BoxSettingChangeRequest {
  section: string
  path: string
  value: boolean | number | string | number[]
}

export interface BoxSettingHit {
  sectionKey: string
  sectionTitle: string
  item: BoxSetting
}

export interface EPGEvent {
  id: number
  start: number // Unix seconds, UTC
  duration: number // seconds
  title: string
  description: string
  serviceReference: string
  serviceName: string
  // Set by GET /api/v1/guide/grid only: the title matches a film already
  // in the Plex library (#32).
  inLibrary?: boolean
}

// backend/internal/hubs.ChannelSchedule, as returned by GET /api/v1/guide/grid:
// every event in the requested window, in chronological order.
// One channel's current and next programme (GET /api/v1/guide/nownext);
// null where the box has no EPG.
export interface NowNext {
  serviceReference: string
  serviceName: string
  now: EPGEvent | null
  next: EPGEvent | null
}

export interface ChannelSchedule {
  serviceReference: string
  serviceName: string
  events: EPGEvent[]
}

// backend/internal/serienrecorder.Marker, as returned by
// GET /api/v1/series/markers.
/** One result of SerienRecorder's series search; `marker` 0 none, 1 active on this box, 2 paused. */
export interface SeriesSearchHit {
  name: string
  info: string
  subtitle?: string
  wlid: string
  fsid: string
  marker: 0 | 1 | 2
}
export interface SeriesSearch {
  available: boolean
  writable: boolean
  hits: SeriesSearchHit[]
  /** The start of the next page; 0 when nothing follows. */
  next: number
}

export interface SeriesMarker {
  id: number
  name: string
  fsid: string
  wlid: string
  active: boolean
  info: string
  channels: string
  numberOfRecords: number
  seasons: string
  recordfolder: string
}

// GET /api/v1/series/markers/{id} (backend/internal/hubs/series_detail.go).
export interface SeriesRecording {
  path: string
  title: string
  description: string
  serviceName: string
  time: number // Unix seconds, UTC
  fileSize: number
  season: number // 0 when the title/description has no S01E02 code
  episode: number
}

export interface SeriesBroadcast {
  id: number
  start: number // Unix seconds, UTC
  duration: number
  title: string
  description: string
  serviceReference: string
  serviceName: string
  hasTimer: boolean
  // The other channels showing the same broadcast (regional variants).
  alsoOn?: string[]
  // Which episode this is, when known: from the EPG or DreamMediaInfo, or —
  // for an absolutely numbered series — matched by its episode title.
  season?: number
  episode?: number
  codeSource?: 'epg' | 'dreammediainfo' | 'tvmaze' | 'recording' | 'serienrecorder'
  episodeStatus?: 'recorded' | 'planned' | 'missing' | 'unmatched'
}

// backend/internal/hubs/series_episodes.go: every episode TVmaze knows.
export type EpisodeStatus = 'recorded' | 'planned' | 'upcoming' | 'missing' | 'aired'
export interface GuideEpisode {
  season: number
  number: number
  name: string
  airdate?: string // YYYY-MM-DD
  airstamp?: number // Unix seconds, UTC
  status: EpisodeStatus
}
export interface GuideSeason {
  season: number
  episodes: GuideEpisode[]
  recorded: number
  planned: number
  missing: number
  upcoming: number
}
export interface EpisodeGuide {
  state: 'ok' | 'off' | 'noMatch' | 'failed'
  source?: string
  showName?: string
  matchable: boolean // recordings carry episode codes, so "missing" means something
  absolute?: boolean // matched by absolute episode number (S00E8610 = TVmaze's 8610)
  seasons: GuideSeason[]
}

// SerienRecorder's own information about a series (its seriesinfo endpoint).
export interface SeriesInfo {
  title: string
  year: string // "2018-"
  info: string // "Drama, Crime, Action (42 min)"
  description: string
  cast?: string[]
}

export interface SeriesDetail {
  marker: SeriesMarker
  info?: SeriesInfo
  cover: boolean // a folder.jpg in the series' folder on the box
  upcoming: UpcomingEpisode[]
  recordings: SeriesRecording[]
  broadcasts: SeriesBroadcast[]
  episodes: EpisodeGuide
  unavailable: Array<'upcoming' | 'recordings' | 'broadcasts'>
}

// backend/internal/serienrecorder.UpcomingEpisode, as returned by
// GET /api/v1/series/upcoming.
export interface UpcomingEpisode {
  series: string
  title: string
  channel: string
  serviceReference: string
  season: string
  episode: string
  startTime: number // Unix seconds, UTC
  fsID: string
}

// backend/internal/ai.Recommendation, as returned by
// POST /api/v1/discovery/recommendations.
export interface Recommendation {
  title: string
  serviceReference: string
  serviceName: string
  start: number // Unix seconds, UTC
  duration: number // seconds
  reason: string
  hasTimer?: boolean // a timer covers it now
  inLibrary?: boolean // the film's title matches one already in a connected library (Plex, Jellyfin or Emby)
}

// The last generated set (GET /api/v1/discovery/recommendations), kept
// server-side per user.
export interface SavedPicks {
  bouquet: string
  generatedAt: number // Unix seconds
  taste?: TasteCounts
  recommendations: Recommendation[]
}

// GET /api/v1/discovery/continue: the next broadcast of a series the user
// follows (SerienRecorder / AutoTimer) or has recordings of.
export interface SeriesToContinue {
  title: string
  serviceReference: string
  serviceName: string
  start: number
  duration: number
  source: 'followed' | 'recorded'
  hasTimer: boolean
}

// GET /api/v1/discovery/status and the same fields on the POST response:
// today's tokens against the daily token limit (shared with the Assistant).
export interface DiscoveryStatus {
  usedToday: number
  dailyLimit: number
}

// GET /api/v1/ai/status (backend/internal/api/aisettings.go).
export interface AiStatus {
  provider: 'openai' | 'claude' | 'compatible'
  configured: boolean
  usedToday: number
  dailyTokens: number
}

// POST /api/v1/ai/test: how the saved provider answered.
export interface AiTestResult {
  ok: boolean
  code: 'ok' | 'not_configured' | 'budget' | 'auth' | 'provider_error' | 'provider_down' | 'unreachable'
}

// backend/internal/plan.Change / .Plan — a previewed change, returned by
// POST /api/v1/timers/plan and applied by POST /api/v1/plans/{id}/apply
// (PRINCIPLES.md, "Preview and confirm").
export interface PlanChange {
  type: string
  before?: unknown
  after?: unknown
}
// GET /api/v1/favourites: what a profile starred. A recording favourite is a series
// name, a Plex one a rating key.
export type FavouriteKind = 'recording' | 'library' | 'plex' | 'jellyfin'
export interface Favourite {
  kind: FavouriteKind
  key: string
  title: string
}

// GET /api/v1/media/recent: one finished recording of the flat list the simple view shows.
export interface RecentRecording {
  path: string
  title: string
  folder: string
  time: number // Unix seconds, UTC
  cover?: boolean
  resume?: number // seconds; where the player stopped
  marked?: boolean // ad breaks are marked, the player skips them
}

// GET /api/v1/media/continue: a recording left part-way.
export interface ContinueItem {
  path: string
  title: string
  folder: string
  resume: number // seconds from the start
  length?: number // seconds; absent when unknown
  watchedAt: number // Unix seconds, UTC
  share?: number // resume / length, 0–1, when the length is known
}

// DreamHub updating itself (backend internal/selfupdate): a newer version and
// the last install.
export interface SelfUpdateRelease {
  version: string
  source: 'feed' | 'github'
  page: string
  package: string
  size?: number
  // The release notes (Markdown, English); empty when GitHub was not reachable.
  notes?: string
}

export interface SelfUpdateRun {
  from: string
  to: string
  source: 'feed' | 'github'
  startedAt: string
  finished: boolean
  ok: boolean
  output?: string
  // The TV plugin changed; it loads at the next enigma2 restart.
  pluginChanged?: boolean
}

export interface SelfUpdateView {
  // false: shown, but nothing can be installed from here (writes off, no updater).
  available: boolean
  // The container image: only a notice; the host pulls the next image.
  container?: boolean
  current: string
  latest: SelfUpdateRelease | null
  checkedAt?: string
  error?: string
  run: SelfUpdateRun | null
}

export interface Plan {
  id: string
  action: string
  createdAt: string
  expiresAt: string
  changes: PlanChange[]
  warnings: Problem[]
  // Set only by a caller with no i18n key of its own to render instead —
  // today just Extension Hub's own actions (internal/extension). Every
  // built-in hub's PlanPreview slot uses its own local i18n text and
  // ignores this.
  summary?: string
}

// backend/internal/dashboard.Tile / .Layout.
export interface DashboardTile {
  type: string // a built-in tile type, or 'custom'
  id?: string // custom tiles only; assigned by the backend on first save
  label: string // i18n key; empty for custom tiles
  width: number
  hidden: boolean
  custom?: CustomTileView
}

// A custom tile's saved view (backend/internal/dashboard.Custom).
export interface CustomTileView {
  title: string
  source: string
  query: ViewQuery
  display: 'list' | 'count' | 'posters'
}

// backend/internal/hub.ViewQuery — zero/absent means "no filter".
export interface ViewQuery {
  text?: string
  olderThanDays?: number
  newerThanDays?: number
  minSizeGB?: number
  withinDays?: number
  fromTime?: string // "HH:MM"
  minDuration?: number // minutes
  warnOnly?: boolean
  unwatched?: boolean
  bouquet?: string
  sort?: string
  limit?: number
}

// backend/internal/hub.ViewSource, from GET /api/v1/dashboard/sources.
export interface ViewSource {
  id: string
  label: string // i18n key
  // Shown instead of label when set: named by the user's data (a Plex
  // library's title).
  name?: string
  hubId: string
  filters: string[]
  sorts: string[] // the first is the default
}

export interface ViewItem {
  title: string
  subtitle?: string
  time?: number // Unix seconds, UTC
  end?: number
  size?: number // bytes
  warn?: boolean
  path?: string
  // A picture for the posters display (a Plex picture path).
  image?: string
  unwatched?: boolean
  // A recording's file, to watch it in the browser.
  recording?: string
}

export interface ViewResult {
  items: ViewItem[]
  total: number
  totalSize?: number
}

export interface DashboardLayout {
  tiles: DashboardTile[]
  // Not customized yet: the role's template (docs/archive/PROFILES_PLAN.md, P4).
  fromTemplate?: boolean
}

// backend/internal/hub.SearchAction: a thing a result can do.
export interface SearchAction {
  id: string
  ref?: string
  path?: string
  params?: Record<string, unknown>
}

// backend/internal/hub.SearchResult, from GET /api/v1/search.
export interface SearchResult {
  hubId: string
  hubLabel: string
  title: string
  subtitle?: string
  path: string
  kind?: string
  /** The popup's tab: tv, library or dreamhub. */
  area?: 'tv' | 'library' | 'dreamhub'
  actions?: SearchAction[]
}

// backend/internal/apitoken.Token / .Created.
// "api" is an app or script (can apply plans); "mcp" and "agent" are for
// assistants and can read and propose, never apply (token_cannot_apply).
export type ApiTokenKind = 'api' | 'mcp' | 'agent'

export interface ApiToken {
  id: number
  name: string
  createdAt: string // RFC3339, UTC
  kind: ApiTokenKind
  allowed: string[] // capability ids an mcp/agent token may call; [] for api
  lastUsedAt?: string // RFC3339, UTC
  notifyProposals?: boolean // a new proposal made with this token raises an inbox notification
}

// backend/internal/proposal.Proposal: what an assistant token proposed.
// It carries the call, not a plan: opening it computes a fresh preview.
export interface Proposal {
  id: number
  origin: string // the token's name
  capability: string // e.g. timer.create
  input: Record<string, unknown>
  reason: string // the assistant's words — untrusted text, shown as plain text
  createdAt: string
  expiresAt: string
}

// POST /api/v1/proposals/{id}/open. A call that no longer fits comes back as
// `problem` with no plan.
export interface ProposalReview {
  proposal: Proposal
  plan: Plan | null
  problem?: { code: string; message: string }
  // Set instead of `plan` for a rule an assistant proposed (capability
  // "rule"): the rule as it would be created and its dry run. The rule's
  // texts are the assistant's words: plain text only.
  rule?: RuleDoc
  dryRun?: RuleDryRun
}

// backend/internal/api's capabilityView, from GET /api/v1/capabilities.
export interface CapabilityInfo {
  id: string
  kind: 'read' | 'event' | 'plan'
  hub: string
  title: string
  description: string
  sensitive: boolean
}

export interface CreatedApiToken extends ApiToken {
  token: string // the plaintext secret — only ever present in the creation response
}

// backend/internal/hubs's changeView, from GET /api/v1/changes. userId is
// absent for a system-detected entry (no user made it — e.g. hub.statusChanged).
export interface ChangeEntry {
  id: number
  at: string // RFC3339, UTC
  userId?: number
  // The profile's name now; absent for the system's own entries and
  // deleted profiles.
  userName?: string
  action: string
  summary: string
  detail: Record<string, unknown>
}

// backend/internal/hubs's backupFile, from GET /api/v1/system/backup and the
// body POST /api/v1/system/backup/restore expects. Never carries secrets or
// passwords (docs/archive/V1_PLAN.md, WP5).
export interface BackupFile {
  version: number
  exportedAt: string // RFC3339, UTC
  settings: Record<string, unknown>
  dashboard: DashboardLayout
  // sections is App6's own addition — opt-in, omitted unless asked for
  // (GET /api/v1/system/backup?sections=apps). Opaque per-section
  // payloads; the UI never inspects their content, only whether a
  // known section id is present.
  sections?: Record<string, unknown>
}

// POST /api/v1/system/backup (docs/archive/PLAN_TAKEOVER.md, T2): the backup sealed
// with a password. Only kdf and the sizes are readable; the rest is base64.
export interface SealedBackupFile {
  version: 2
  exportedAt: string // RFC3339, UTC
  encrypted: {
    kdf: 'argon2id'
    time: number
    memoryKiB: number
    threads: number
    salt: string
    nonce: string
    ciphertext: string
  }
}

// What else a sealed backup carries (docs/archive/PLAN_TAKEOVER.md, T3): secrets
// (secret settings, password hashes, profiles with PIN hashes, IPTV logins)
// and the certificate authority. A restore previews them by name only, as
// plan changes secret.setting.<key>, secret.password.<key>,
// secret.profile.replace|add, secret.iptv.replace|add and secret.ca.
export interface BackupSecretsChoice {
  secrets?: boolean
  ca?: boolean
}

// "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6), the taking end:
// POST /api/v1/system/takeover answers the ticket, the restore plan is
// pending until the box's administrator has confirmed.
export interface TakeoverTicket {
  id: string
  box: string
  expiresAt: string
}

export interface TakeoverPending {
  state: 'pending'
  expiresAt: string
}

// The giving end: GET /api/v1/system/takeover/incoming. hub is the asking
// DreamHub's token name ("Hub: <hostname>"), address where it asked from.
export interface IncomingTakeover {
  id: string
  hub: string
  address: string
  secrets: boolean
  ca: boolean
  encrypted: boolean
  state: 'pending' | 'ready'
  createdAt: string
  expiresAt: string
}

// GET /api/v1/system/backup/sections (App6, docs/APPSHUB_PLAN.md).
export interface BackupSectionsList {
  sections: {
    id: string
    items: { id: string; name: string; sizeBytes: number; defaultIncluded: boolean }[]
  }[]
}

// GET /api/v1/system/backup/files (App15): backups kept on the box.
export interface StoredBackup {
  name: string
  sizeBytes: number
  createdAt: string // RFC3339, UTC
}

// GET /api/v1/apps/restorable (App15): apps whose choices are stored on the
// box but which are not installed.
export interface RestorableApp {
  id: string
  name: string
  root: string
  custom?: boolean
}

// backend/internal/hubs's logEntryView, from GET /api/v1/admin/logs.
export interface LogEntry {
  time: string // RFC3339, UTC
  unit?: string
  level: 'emerg' | 'alert' | 'crit' | 'err' | 'warning' | 'notice' | 'info' | 'debug'
  message: string
}

// backend/internal/hubs's crashLogView, from GET /api/v1/admin/crashlogs.
export interface CrashLog {
  name: string
  at?: string // RFC3339, UTC — parsed from the file name, when it carries one
  size: number
}

// backend/internal/hubs.scriptView — AdminHub's script library (A3).
export interface AdminScript {
  id: number
  name: string
  uploadedAt: string // RFC3339, UTC
}

// backend/internal/hubs.scriptRunView — one past run of a script.
export interface ScriptRun {
  startedAt: string // RFC3339, UTC
  finishedAt: string // RFC3339, UTC
  exitCode: number
  output: string
}

// apt.Package — AdminHub's package browser (A2), read-only so far.
export interface AdminPackage {
  name: string
  category: string
  version: string
  availableVersion?: string
  upgradable: boolean
  description: string
  // The DreamHub hubs that use this package (hub.Descriptor.Packages).
  neededBy?: string[]
  // A package a hub needs that isn't installed ("needed" view only).
  missing?: boolean
  // What the tab shows (backend internal/pkginfo): the curated text, else
  // the package's own description, else nothing.
  info: PackageInfo
}

export interface PackageInfo {
  description: string
  category: string
  categoryLabel: string
  neededBy?: string[]
  source: 'curated' | 'package' | 'none'
}

export interface PackageCategory {
  id: string
  label: string
}

// apt.Step — one package a package plan installs, upgrades or removes.
export interface PackageStep {
  kind: 'install' | 'upgrade' | 'remove' | 'downgrade'
  name: string
  oldVersion?: string
  newVersion?: string
}

// dockersetup.State — whether Docker is set up on the box (AppsHub).
export interface DockerSetupState {
  supported: boolean
  version?: string
  overlay: boolean
  configured: boolean
  dockerRunning: boolean
  helperRunning: boolean
  ready: boolean
  freeBytes: number
}

// dockersetup.Step — one thing "Set up Docker" (or "Uninstall Docker") would do.
export interface DockerSetupStep {
  kind: 'overlay' | 'download' | 'config' | 'services' | 'containers' | 'modules' | 'files' | 'data'
  detail?: Record<string, string>
}

// The most recent package apply and apt-get's output.
export interface PackageRun {
  at: string
  action: string
  steps: PackageStep[]
  ok: boolean
  output: string
}

// apt.Feed — AdminHub's feed list, with a trust signal (A2).
// extension.Widget — Extension Hub's own fixed widget vocabulary
// (docs/archive/EXTENSIONHUB_PLAN.md, E1): never frontend code of its own, just
// these shapes, rendered with DreamHub's own components. Fields not used
// by `type` are simply absent.
export interface ExtensionListRow {
  label: string
  value: string
  icon?: string
}
export interface ExtensionWidget {
  type:
    | 'status' | 'meter' | 'list' | 'action'
    // Schema 4 (declarative extensions)
    | 'value' | 'toggle' | 'buttons' | 'table' | 'chips' | 'text' | 'qr' | 'timeline'
  label: string
  value?: string
  tone?: 'good' | 'warn' | 'bad'
  current?: number
  min?: number
  max?: number
  unit?: string
  rows?: ExtensionListRow[]
  actionId?: string
  buttonLabel?: string
  // Schema 3: also shown on the start page.
  tile?: boolean
  // Schema 4. Every text is shown as plain text, whatever the box or a
  // device delivered.
  section?: string
  // The value is the last known one; its source cannot be read now.
  stale?: boolean
  age?: number // seconds
  trend?: 'up' | 'down' | 'flat'
  checked?: boolean // toggle; absent while unknown
  buttons?: { actionId: string; label: string }[]
  head?: string[]
  body?: string[][]
  chips?: { label: string; value: string; tone?: 'good' | 'warn' | 'bad' }[]
  text?: string
  entries?: { at: string; label: string; value?: string }[]
}

// hubs.cardView — one registered extension's card.
// extdecl.Describe — the plain lists a plan or the manage screen shows for a
// declarative extension (never header values, bodies or secret values). Texts
// that come from the manifest are untrusted: print them as plain text.
export interface DeclSummary {
  id: string
  name: string
  description?: string
  hosts: string[]
  internet: boolean
  selfSigned: boolean
  secrets: string[]
  sources: { id: string; every: number; kind: 'http' | 'capability'; method?: string; host?: string; path?: string; capability?: string }[]
  actions: {
    id: string
    title: string
    permission: string
    safeToAutomate: boolean
    steps: { kind: 'http' | 'wol' | 'wait' | 'notify'; method?: string; host?: string; path?: string; mac?: string; broadcast?: string; seconds?: number; text?: string }[]
  }[]
  events: { id: string; source: string; field: string; when?: 'becomes' | 'above' | 'below'; value?: unknown; debounce?: number }[]
  webhook?: { event: string; params: string[] }
  widgets: number
}

// extdecl.Reach — what a change adds to what an extension may do.
export interface DeclReach {
  hosts?: string[]
  secrets?: string[]
  actions?: string[]
  changedActions?: string[]
  changedEvents?: string[]
  internet?: boolean
  selfSigned?: boolean
  webhook?: boolean
}

// api.declView — a stored declarative extension for the manage screen.
export interface DeclExtension {
  id: string
  name: string
  enabled: boolean
  pausedReason?: string
  revision: number
  summary: DeclSummary
  secrets: { name: string; set: boolean }[]
  webhook?: { event: string; params: string[]; set: boolean; path: string }
  manifest: Record<string, unknown>
  updatedAt: string
}

// api.probeView — what a dry run read from one source.
export interface DeclProbeSource {
  source: string
  reachable: boolean
  code?: string
  message?: string
  fields?: Record<string, unknown>
}

export interface DeclProbe {
  sources: DeclProbeSource[]
  card: { id: string; name: string; columns: number; widgets: ExtensionWidget[] }
}

export interface ExtensionCard {
  id: string
  name: string
  icon: string
  admin: boolean
  status: 'available' | 'degraded' | 'unavailable'
  problems: Problem[]
  widgets: ExtensionWidget[]
  settings?: boolean
  // Declarative extensions (docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md):
  // the card says which kind it is, how many columns its grid has and
  // whether it is paused.
  declarative?: boolean
  columns?: number
  paused?: boolean
}

// extension.SettingField — one input of an extension's settings form.
export interface ExtensionSetting {
  key: string
  label: string
  type: 'text' | 'secret' | 'bool' | 'select' | 'info' | 'link'
  help?: string
  value?: string
  set?: boolean
  options?: { value: string; label: string }[]
}

// hubs.StorageChoice — one place an app can be stored.
export interface AppStorageChoice {
  path: string
  label: string
  freeBytes: number
  default?: boolean
}

// hubs.catalogEntry — one curated AppsHub app (docs/APPSHUB_PLAN.md, App3).
export interface CatalogApp {
  portEditable?: boolean
  // A bundled UI icon name; empty: the category's.
  icon?: string
  // The install form's inputs (a compose file's variables), labels in the
  // requested language.
  fields: AppField[]
  id: string
  name: string
  category: string
  description: string
  image: string
  // The catalog's plain-English hint for this box.
  note?: string
  // Helper containers installed along with it (e.g. "db").
  services?: string[]
  // Memory limit of all its containers together; its web port.
  memoryMB: number
  port?: number
  compatible: boolean
  installed: boolean
}

// compose.Field — one input of the install form (docs/APPSHUB_PLAN.md, App12).
export interface AppField {
  name: string
  label: string
  description?: string
  type: 'port' | 'path' | 'number' | 'text'
  default?: string
  required?: boolean
  secret?: boolean
  // Only shown in the advanced view (the web port and required fields never are).
  advanced?: boolean
  webPort?: boolean
}

// compose.Issue — one reason a compose file is refused, or one note about it.
// `code` is stable and translated under apps.compose.issue.<code>.
export interface ComposeIssue {
  code: string
  service?: string
  key?: string
  detail?: string
  line?: number
  message: string
}

// hubs.elevatedItem — something beyond a plain container that needs the
// person's explicit confirmation.
export interface ElevatedItem {
  service?: string
  kind: 'privileged' | 'capability' | 'device' | 'pid' | 'ipc'
  value?: string
}

// hubs.parsedApp — the form for an admin's own container (POST
// /api/v1/apps/custom/parse).
export interface ParsedApp {
  // The normalized compose file, sent back with the install request.
  compose: string
  id: string
  name: string
  description?: string
  note?: string
  fields: AppField[]
  services: { name: string; image: string }[]
  elevated: ElevatedItem[]
  notes: ComposeIssue[]
  webPort?: number
  portEditable?: boolean
  memoryMB: number
}

// POST /api/v1/apps/install/plan — a curated app by id, or the admin's own
// compose file; the same values, extra rows and storage choice for both.
export interface InstallRequest {
  appId?: string
  custom?: { compose: string; name: string }
  storage?: string
  memoryLimitMB?: number
  values?: Record<string, string>
  extra?: {
    env: { key: string; value: string }[]
    ports: { port: number; udp: boolean }[]
    paths: { host: string; container: string; readOnly: boolean }[]
  }
  confirmElevated?: boolean
}

// GET /api/v1/apps/installed/{id}/edit — what the install form is
// pre-filled with (App13). Secret values never come back: secretSet names the
// fields that have one, extra rows with keep are secrets that stay.
export interface AppEditView {
  kind: 'catalog' | 'custom'
  app: CatalogApp | ParsedApp
  known: boolean
  values: Record<string, string>
  secretSet: string[]
  extra: {
    env: { key: string; value: string; keep?: boolean }[]
    ports: { port: number; udp: boolean }[]
    paths: { host: string; container: string; readOnly: boolean }[]
  }
  memoryLimitMB: number
  storage: { path: string; label: string; freeBytes: number }
}

// GET /api/v1/apps/docker/images — images no container uses.
export interface UnusedImages {
  images: { id: string; tags: string[]; sizeBytes: number }[]
  reclaimableBytes: number
  // The previous versions kept for "Roll back"; the clean-up never removes them.
  kept: { appId: string; service?: string; imageId: string; sizeBytes: number }[]
  keptBytes: number
}

// GET /api/v1/apps/updates — one count over packages and containers (App14).
export interface UpdatesView {
  packages: { name: string; from: string; to: string; touchesEnigma2?: boolean }[]
  containers: { id: string; appId: string; name: string }[]
  count: number
  // DreamHub's own package has an update; it is not part of "Update all".
  selfUpdate: boolean
  // Whether an update could start now; why not and until when (Unix seconds).
  window: { closed: boolean; reason?: 'recording' | 'starting'; name?: string; until?: number }
  auto: { containers: boolean; packages: boolean }
}

// One step of the combined update plan, in the order it runs.
export interface UpdateStep {
  kind: 'container' | 'package'
  name: string
  appId?: string
  change?: 'upgrade' | 'install' | 'remove' | 'downgrade'
  from?: string
  to?: string
  touchesEnigma2?: boolean
}

export interface UpdatePlan {
  plan: Plan
  steps: UpdateStep[]
  // Apps that can't be updated (their settings no longer validate), with why.
  skipped: { name: string; reason: string }[]
  order: string[]
}

// What a failed "Update all" says (the error's details).
export interface UpdateFailureDetails {
  done: string[]
  failed: { kind: 'container' | 'package'; name: string; appId?: string; code: string; reason: string; rolledBack?: boolean; output?: string }[]
  skipped: string[]
}

// What an install plan will create (Plan.changes[0].after for apps.install).
export interface InstallPreviewContainer {
  service?: string
  image: string
  memoryMB: number
  ports?: { port: number; udp?: boolean; local?: boolean }[]
  mounts?: { host: string; container: string; readOnly?: boolean }[]
  env?: { key: string; value: string; masked?: boolean; generated?: boolean }[]
  command?: string[]
  elevated?: { privileged?: boolean; capAdd?: string[]; devices?: string[]; pidHost?: boolean; ipcHost?: boolean }
}

// hubs.searchResult — one free-search hit, not yet arch-checked.
export interface AppSearchResult {
  image: string
  description: string
  stars: number
}

// GET /api/v1/apps/manifest.
export interface AppManifest {
  architectures: { architecture: string; variant?: string }[]
  compatible: boolean
}

// hubs.installedApp — one running or stopped app (docs/APPSHUB_PLAN.md, App4).
export interface InstalledApp {
  id: string
  appId: string
  name: string
  image: string
  state: string
  hostPort?: number
  upgradable?: boolean
  // Starts when the box starts; the edit form can be opened; the row's picture.
  autostart: boolean
  editable: boolean
  // The version before the last update is kept: "Roll back" is offered.
  rollBack?: boolean
  icon?: string
  category?: string
  // The app's helper containers (e.g. its database), each with own logs.
  services?: { id: string; service: string; image: string; state: string }[]
}

// GET /api/v1/apps/console/status (docs/APPSHUB_PLAN.md, App5) — the
// exact same shape TerminalStatus above uses, Terminal's own posture
// reused for a per-container console.
export interface AppConsoleStatus {
  available: boolean
  authOn: boolean
  enabled: boolean
}

export interface AdminFeed {
  name: string
  url?: string
  enabled: boolean
  known: boolean
}

// GET /api/v1/admin/terminal/status.
export interface TerminalStatus {
  // false on a system without shellinaboxd configured (not running on the box).
  available: boolean
  // DreamHub's own password protection must be on before the terminal can be enabled.
  authOn: boolean
  enabled: boolean
}

export interface LogLevel {
  level: 'info' | 'debug'
  until?: string // RFC3339, UTC — only while level is "debug"
}

// backend/internal/api's notificationView — the core event bus's feed
// (docs/archive/V1_PLAN.md, WP7), from GET /api/v1/notifications and pushed live
// over GET /api/v1/events/stream. key is an i18n key, params its
// arguments — never finished text, translated client-side like
// status.Problem everywhere else.
export interface Notification {
  id: number
  at: string // RFC3339, UTC
  key: string
  params: Record<string, unknown>
  read: boolean
  // The box the event is about; only with more than one box.
  box?: { id: string; name: string; color?: string }
}

// backend/internal/ai.Taste, from GET /api/v1/discovery/taste: exactly what
// "use my taste" sends to the AI provider.
export interface TasteProfile {
  recordings: string[]
  series: string[]
  timers: string[]
  autoTimers: string[]
}

export interface TasteCounts {
  recordings: number
  series: number
  timers: number
  autoTimers: number
}

// backend/internal/enrich.Info, from POST /api/v1/enrich/lookup.
export interface EnrichInfo {
  source: string // "dreammediainfo" (the plugin's own data, pictures via TMDB) or "tmdb"
  fsk?: string // German age rating, from DreamMediaInfo
  kind: 'movie' | 'tv'
  id: number
  title: string
  originalTitle?: string
  year?: number
  overview?: string
  rating?: number // 0-10
  votes?: number
  genres?: string[]
  poster?: string // image path for /api/v1/enrich/image
  backdrop?: string
}

// What further databases add to one title (GET /api/v1/enrich/extras).
export interface EnrichExtras {
  imdbId?: string
  imdb?: number // 0-10
  imdbVotes?: number
  rottenTomatoes?: number // Tomatometer, percent
  metascore?: number // 0-100
  logo?: string // fanart.tv image path for /api/v1/enrich/logo
}

export interface EnrichQuery {
  title: string
  kind?: 'movie' | 'tv'
}

// backend/internal/hubs/media_batch.go: one recording of a batch rename.
// One recording in "Save covers" (POST /api/v1/media/covers/plan).
export interface CoverItem {
  path: string
  title: string
  status: 'write' | 'has_cover' | 'skipped'
  reason?: string // an error.media code, for skipped
  files?: string[] // file names to be written
  poster?: string // TMDB image path, for the thumbnail
}

// POST /api/v1/media/kodi/plan (docs/RENAME_PLAN.md, R6): Kodi's .nfo files
// and artwork, next to a recording and in its series folder.
export interface KodiItem {
  path: string
  title: string
  kind?: 'movie' | 'episode'
  season?: number
  episode?: number
  status: 'write' | 'has_files' | 'skipped'
  reason?: string // an error.media code, for skipped
  show?: string // the series folder, relative to the recording folder
  files?: string[] // names written next to the recording
  kept?: string[] // names Kodi reads that are there already, left as they are
}

export interface KodiShow {
  folder: string
  title: string
  files?: string[]
  kept?: string[]
}

export interface BatchRenameItem {
  path: string
  before: string // base name, without .ts
  after?: string
  folder?: string // new folder relative to the recording folder, when it moves
  files?: number
  status: 'rename' | 'unchanged' | 'skipped'
  reason?: string // an error.media code, for skipped
  source?: NameSource // where `after` comes from
  confidence?: NameConfidence
  candidates?: NameCandidate[] // other names the sources gave
  show?: BatchShow // the series the title was matched to
  ai?: BatchAIAnswer // what the AI read from the recording (R4)
  fields?: { title: string; year?: number; season?: number; episode?: number; episodeTitle?: string } // what the name is built from
}

// The batch plan's Plex step (R5): the libraries Plex will be asked to scan
// after the rename, or why it will not be (plex_not_configured, plex_offline,
// plex_unauthorized, plex_no_library).
export interface BatchJellyfinScan {
  server?: 'jellyfin' | 'emby'
  error?: string // jellyfin_not_configured, jellyfin_offline, jellyfin_unauthorized
}

export interface BatchPlexScan {
  libraries?: { id: string; title: string }[]
  error?: string
}

// The AI's answer for one unclear row: the fields it read and why. Sent back
// with the next preview so planning again does not ask again.
export interface BatchAIAnswer {
  fields: { title: string; year?: number; season?: number; episode?: number; episodeTitle?: string }
  reason: string
}

// The series a batch row's title was matched to on TMDB / TVmaze (remembered per box).
export interface BatchShow {
  source: 'tmdb' | 'tvmaze'
  id: number
  name: string
  title: string // the recording title the match is kept for
  manual?: boolean // the person's choice
}
// POST /api/v1/media/rename/shows — a series found under a title.
export interface ShowHit {
  source: 'tmdb' | 'tvmaze'
  id: number
  name: string
  year?: number
}

// GET /api/v1/media/rename/undo — the latest batch rename that can still be undone (R3).
export interface UndoBatch {
  id: number
  at: string
  expiresAt: string
  recordings: number
  files: number
  // "rename" (a batch rename) or "move" (POST /media/move/plan); older servers send none.
  kind?: 'rename' | 'move'
}
// GET /api/v1/media/folders — every folder of the recording folders.
export interface MediaFolders {
  roots: string[]
  folders: string[]
  complete: boolean
}
// POST /api/v1/media/folders/delete/plan — what a folder to delete holds.
export interface FolderContents {
  path: string
  name: string
  recordings: string[] // relative names, at most 60
  recordingCount: number
  files: number
  folders: number
  bytes: number
}
// POST /api/v1/media/move/plan — one recording of a move.
export interface MoveItem {
  path: string
  name: string
  status: 'move' | 'unchanged' | 'skipped'
  reason?: string
  files?: number
}
// POST /api/v1/media/rename/undo/plan — one recording going back.
export interface UndoItem {
  from: string
  to: string
  before: string // base names
  after: string
  files: number
}
export type UndoReason = 'missing' | 'changed' | 'name_taken' | 'media_in_use'
export interface UndoProblem {
  path: string
  reason: UndoReason
}

export type NameSource = 'metadata' | 'filename' | 'tmdb' | 'tvmaze' | 'ai' | 'manual'
export type NameConfidence = 'sure' | 'likely' | 'unclear'
export interface NameCandidate {
  name: string
  source: NameSource
}

// GET /api/v1/control/current — what the box shows right now.
export interface CurrentService {
  serviceReference: string
  serviceName: string
  providerName: string
  kind: 'tv' | 'radio' | 'recording'
  now: EPGEvent | null
  next: EPGEvent | null
  volume: number
  muted: boolean
  inStandby: boolean
}

// GET /api/v1/admin/services — one systemd unit on the box.
export interface ServiceUnit {
  name: string // "enigma2.service"
  description: string
  active: string // systemd's ActiveState: active, inactive, failed, activating, …
  sub: string
  since?: string // RFC 3339, while active
  mainPid?: number
  memory?: number // bytes
  restarts: number // automatic restarts by systemd
}

// GET/POST /api/v1/system/selftest — the box self-test.
export interface SelfTestCheck {
  id: string
  status: 'ok' | 'warn' | 'fail' | 'skip'
  code: string // detail line, under system.selftest.result
  params?: Record<string, string | number | boolean>
  ms: number
}
export interface SelfTestReport {
  startedAt: string
  checks: SelfTestCheck[]
  captured: string[] // files kept next to the report (none in mock mode)
}

// backend/internal/plex and internal/hubs/plex.go — PlexHub, "Plex Mediathek".
export interface PlexPart {
  id: number
  key: string
  size?: number
  container?: string
}
export interface PlexMedia {
  container?: string
  videoCodec?: string
  audioCodec?: string
  audioChannels?: number
  videoResolution?: string
  bitrate?: number
  parts?: PlexPart[]
}
export interface PlexItem {
  ratingKey: string
  type: 'movie' | 'show' | 'season' | 'episode'
  title: string
  showKey?: string
  seasonKey?: string
  showTitle?: string
  seasonTitle?: string
  index?: number
  parentIndex?: number
  year?: number
  summary?: string
  thumb?: string
  art?: string
  logo?: string // transparent title logo (Plex's clearLogo)
  genres?: string[]
  rating?: number
  contentRating?: string
  duration?: number // ms
  viewCount?: number
  viewOffset?: number // ms
  lastViewedAt?: number
  leafCount?: number
  viewedLeafCount?: number
  childCount?: number
  addedAt?: number // Unix seconds
  aired?: string
  media?: PlexMedia[]
  watched: boolean
}
// Where an answer's data came from: the server just now (online) or the
// cache from syncedAt.
export interface PlexMeta {
  online: boolean
  syncedAt?: number
}
export interface PlexLibrary {
  id: string
  title: string
  type: 'movie' | 'show'
  count: number
  selected: boolean
}
export interface PlexStatus {
  configured: boolean
  canPlay: boolean
  online?: boolean
  error?: '' | 'unreachable' | 'unauthorized'
  server?: { name: string; version: string }
  syncedAt?: number
  syncing?: boolean
  url?: string
  machineId?: string
}
export interface PlexServerChoice {
  name: string
  id: string
  owned: boolean
  connections: { uri: string; local: boolean }[]
}
export interface PlexPin {
  id: number
  code: string
  expiresAt: string
  linkUrl: string
}

// backend/internal/jellyfin and internal/hubs/jellyfin.go — the Jellyfin / Emby hub.
export interface JellyfinMedia {
  id: string
  container?: string
  size?: number
  bitrate?: number // kbit/s
  videoCodec?: string
  audioCodec?: string
  audioChannels?: number
  videoResolution?: string
}
export interface JellyfinItem {
  id: string
  type: 'movie' | 'series' | 'season' | 'episode'
  title: string
  seriesId?: string
  seasonId?: string
  seriesTitle?: string
  seasonTitle?: string
  index?: number
  parentIndex?: number
  year?: number
  summary?: string
  // The ids of the items whose picture, backdrop and logo this item shows.
  thumbId?: string
  artId?: string
  logoId?: string
  genres?: string[]
  rating?: number
  contentRating?: string
  duration?: number // ms
  viewCount?: number
  viewOffset?: number // ms
  lastViewedAt?: number
  leafCount?: number
  viewedLeafCount?: number
  childCount?: number
  addedAt?: number // Unix seconds
  aired?: string
  providerIds?: Record<string, string>
  media?: JellyfinMedia[]
  watched: boolean
}
export interface JellyfinLibrary {
  id: string
  title: string
  kind: 'movies' | 'tvshows'
  count: number
  selected: boolean
}
export type JellyfinKind = 'jellyfin' | 'emby'
export interface JellyfinStatus {
  configured: boolean
  canPlay: boolean
  // Address and key are set, the account is not chosen yet.
  needsUser: boolean
  online?: boolean
  error?: '' | 'unreachable' | 'unauthorized'
  server?: { id: string; name: string; version: string; product?: string; kind: JellyfinKind }
  kind?: JellyfinKind
  syncedAt?: number
  syncing?: boolean
  url?: string
}
export interface JellyfinUser {
  id: string
  name: string
}

// ChannelHub (backend/internal/hubs/channels.go, docs/archive/CHANNELHUB_PLAN.md).
export interface ChannelBouquet {
  ref: string
  name: string
  kind: 'tv' | 'radio'
  count: number
  /** Names of the feeds that list this bouquet by choice (Live TV → On other devices). */
  feeds?: string[]
}

export interface BouquetEntry {
  ref: string
  name: string
  marker?: boolean
  quality?: 'sd' | 'hd' | 'uhd'
  picon: boolean
  // An internet channel (no tuner, so no recording): a plain stream, or a Netcast entry.
  stream?: 'iptv' | 'netcast'
  // The Netcast source of a Netcast entry.
  source?: string
  // Plays through the Vavoo proxy, which has to be running.
  vavoo?: boolean
  // Encrypted (a pay channel); on the box's parental block list. Absent when free, unlocked or not known.
  pay?: boolean
  locked?: boolean
  now?: EPGEvent
}

export interface ChannelInfo {
  ref: string
  name: string
  provider?: string
  kind: 'tv' | 'radio'
  quality?: 'sd' | 'hd' | 'uhd'
  firstSeen: number // Unix seconds
  // Appeared after DreamHub's first look at the box's list.
  new?: boolean
  // The box no longer lists it.
  gone?: boolean
  bouquets: string[]
  // An internet channel found in a bouquet (the box's own lists hold none).
  stream?: 'iptv' | 'netcast'
  source?: string
  vavoo?: boolean
  pay?: boolean
  locked?: boolean
  // Where the box's own service comes from: a satellite's position in tenths of a degree ("192",
  // west negative), "T" terrestrial, "C" cable.
  satellite?: string
}

// One place of the satellite filter; name is satellites.xml's, empty when it has none.
export interface ChannelSatellite {
  key: string
  name?: string
  count: number
}

// What the channel lists can show of the box's own files (GET /api/v1/channels/access).
export interface ChannelAccess {
  payKnown: boolean
  lockKnown: boolean
  parentalConfigured: boolean
  locked: number
}

// The Vavoo proxy of the box (GET /api/v1/channels/vavoo-proxy).
export interface VavooProxyStatus {
  state: 'running' | 'stopped' | 'off' | 'notNeeded' | 'lowMemory' | 'unavailable'
  enabled: boolean
  entries: number
  memoryMB: number
}

export interface ChannelIssue {
  kind: 'duplicate' | 'gone' | 'noEpg' | 'noPicon'
  bouquetRef: string
  bouquet: string
  ref: string
  name: string
}

export interface PiconSet {
  name: string
  path: string
  covered: number
}

// A line of how a bouquet should look (POST /api/v1/channels/bouquet/plan);
// a new heading has no ref yet.
export interface DraftEntry {
  ref: string
  name: string
  marker?: boolean
}

/** A draft of one bouquet; base is the revision (GET /channels/bouquet) it was made from. */
export interface BouquetDraftBody {
  ref: string
  kind: 'tv' | 'radio'
  entries: DraftEntry[]
  base?: string
}

export interface ChannelBackup {
  filename: string
  createdAt: string
  summary: string
  /** The file is still on the box; absent when the box could not say. Backups sit in its /tmp, gone after a restart. */
  available?: boolean
  /** DreamHub holds the bouquet list of that moment itself (the last ten changes): the restore works after a restart. */
  hasCopy?: boolean
}

// backend/internal/hubs.SatelliteRow / Transponder — the satellites tab (B11).
export interface SatelliteRow {
  key: string
  name?: string
  transponders: number
  services: number
  inUse: boolean
}
export interface Transponder {
  frequency: number
  symbolRate: number
  polarization: string
  system: string
  modulation?: string
  fec?: string
}

// backend/internal/hubs.ChannelChange — before/after of a channel plan's
// changes ("channel.move", "channel.add", "bouquet.rename", …).
export interface ChannelChange {
  name?: string
  newName?: string
  from?: number
  to?: number
  // What an internet entry is, for the same badge as in the list.
  stream?: 'iptv' | 'netcast'
  source?: string
  vavoo?: boolean
  // Set when one plan changes several bouquets: the bouquet the line is about.
  bouquet?: string
  // What an entry edit sets (channel.entry.*): the new address's host (never
  // the address), the guide channel's name, the service type.
  host?: string
  guide?: string
  type?: number
}

// logosearch.Entry — one logo of the public TV-logo collection.
export interface LogoResult {
  path: string
  name: string
  country: string
}

// POST /api/v1/channels/sync/plan — copy the bouquets of another box (M8).
export interface ChannelSyncResult {
  plan: Plan
  bouquets: { name: string; kind: 'tv' | 'radio'; action: 'create' | 'update' | 'unchanged'; channels: number; changes: number; missing?: string[] }[]
}

// POST /api/v1/channels/iptv/read and /iptv/upload — a playlist as read by
// the box (docs/archive/NETCAST_PLAN.md, N1). The stream addresses stay on the server;
// a channel only says where it points and whether its address holds a login.
export interface IptvChannel {
  id: number
  name: string
  group?: string
  tvgId?: string
  host: string
  scheme: string
  radio?: boolean
  hasLogin?: boolean
  hasLogo?: boolean
  duplicate?: boolean
  needsHeaders?: boolean
  // Names of the channel's other streams (Vavoo), in the order a variant counts them.
  variants?: string[]
  // The channel's identity at its provider (what favourites and hidden
  // channels name it by) — set on lists read through the IPTV hub.
  ref?: string
  // A channel of an adult group; only a profile that may see those is given them.
  adult?: boolean
  // The channel number the list gives (tvg-chno).
  number?: number
}

export interface IptvList {
  token: string
  name: string
  // The address without login and query; empty for an uploaded file.
  source: string
  fromFile: boolean
  channels: IptvChannel[]
  groups: { name: string; count: number; adult?: boolean }[]
  skipped: { reason: 'scheme' | 'invalid'; count: number }[]
  truncated: boolean
  limit: number
  // Set for a list made from one of the profile's folders (the id of the folder).
  folderId?: number
}

// A playlist DreamHub remembers to compare with its bouquet (N1). The address
// is never sent, only `source`, which has no login or query.
export interface IptvSource {
  id: number
  name: string
  source: string
  bouquet: string
  bouquetRef: string
  kind: 'tv' | 'radio'
  comparedAt?: string
  // The bouquet is no longer on the box.
  gone?: boolean
}

// GET /api/v1/channels/iptv/providers — a place internet channels come from.
// `address` has no login, query or fragment; the address itself is never sent.
export interface IptvProvider {
  id?: number
  ref: string
  kind: 'playlist' | 'xtream' | 'file' | 'streams' | 'netcast'
  name: string
  address: string
  withLogin?: boolean
  // Xtream: the account's xmltv.php is also a guide source.
  xmltv?: boolean
  // Managed elsewhere (the Netcast tab).
  readOnly?: boolean
  // Set by add and edit: how many channels the list had when it was read.
  channels?: number
}

// POST /api/v1/channels/iptv/streams — one hand-made stream, kept in My streams.
export interface IptvStreamBody {
  source: string
  name: string
  url: string
  group?: string
  type?: 4097 | 1
  guide?: string
}
export interface IptvStreamResult {
  provider: IptvProvider
  // What a bouquet entry made from it carries, name included.
  reference: string
  // The one check of the address: ok, login, gone, unreachable, error, blocked, unchecked.
  check: string
  streams: number
  created?: boolean
}

export interface IptvCompareItem {
  id: number
  action: 'update' | 'gone' | 'new'
  name: string
  // The name in the bouquet, when it differs from the list's.
  oldName?: string
  group?: string
  host?: string
  hasLogin?: boolean
  hasLogo?: boolean
}

export type IptvProbe = 'ok' | 'login' | 'gone' | 'unreachable' | 'error' | 'blocked' | 'unchecked' | 'unknown'

export interface IptvCompare {
  token: string
  source: IptvSource
  items: IptvCompareItem[]
  unchanged: number
  listSize: number
  truncated: boolean
}

// A channel of the box that can lend its guide to an internet channel.
export interface IptvTwin {
  ref: string
  name: string
  hd?: boolean
}

export interface IptvTwinSuggestion {
  id: number
  remembered?: IptvTwin
  sure?: IptvTwin
  candidates: IptvTwin[]
}

// A channel's programme as the check finds it: in a guide file (ok), through a
// remembered twin, on the box, still loading, none, or an account's channel the
// check did not get to (unknown).
export type GuideState = 'ok' | 'twin' | 'box' | 'loading' | 'none' | 'unknown'

// POST /api/v1/netcast/guide/state — Guide ✓ / ✗ per channel.
export interface IptvGuideState {
  channels: { provider: string; channel: string; state: GuideState }[]
  guideLoading: boolean
}

// POST /api/v1/netcast/review — what the assistant found for a selection of internet channels.
export interface IptvLookChannel {
  provider: string
  channel: string
  name: string
  group?: string
  guide: { state: GuideState; source?: string }
  twin: { current?: IptvTwin; suggested?: IptvTwin; candidates: IptvTwin[] }
  picon: { has: boolean; own?: boolean; candidates: LogoResult[]; unavailable?: boolean }
}

export interface IptvLook {
  channels: IptvLookChannel[]
  missing: number
  guideLoading: boolean
}

export interface IptvTwinHit extends IptvTwin {
  // What it shows now (Unix seconds, UTC), null without a guide.
  now: { title: string; start: number; end: number } | null
}

export interface IptvPlanResult {
  plan: Plan
  // Logos the list gives: how many are fetched after the change is confirmed, and from which servers.
  logos?: { count: number; hosts: string[] }
  skipped: { id: number; name: string; reason: string }[]
}

/** What one tuner is doing now — only boxes with OpenWebif tell (`live` is
 * "19.2° O / Das Erste HD" while it serves the TV picture, `rec` the
 * recording; both empty when free). */
export interface TunerState {
  name: string
  live: string
  rec: string
}

// A guide source (N5): an XMLTV file, from the curated list or a repository.
export interface GuideSource {
  id: string
  name: string
  url: string
  region?: string
}

export interface RepoFile {
  name: string
  path: string
  kind: 'guide' | 'playlist'
  size: number
  url: string
}

export interface RepoListing {
  repo: string
  ref: string
  dir: string
  files: RepoFile[]
  dirs: string[]
}

export interface GuideCoverage {
  known: number
  total: number
  sourceChannels: number
  truncated: boolean
  missing: { id: number; name: string }[]
  missingCount: number
}

// Netcast's source files on the box, read only (N3). No logins: a source only
// says it has one.
export interface NetcastSource {
  id?: string
  name: string
  mediaType?: string
  address?: string
  hasLogin?: boolean
  desc?: string
}

export interface NetcastFile {
  name: string
  kind: 'server' | 'epg'
  sources: NetcastSource[]
  settings?: Record<string, string>
}

export interface NetcastSources {
  available: boolean
  // The box has a way to change these files.
  writable: boolean
  files: NetcastFile[]
  // The box listed its folder; false means only well-known names were tried.
  listed: boolean
  unreadable: string[]
  installed: boolean
  problem?: 'no_sources'
}

export interface NetcastPlanBody {
  action: 'add' | 'update' | 'remove'
  kind: 'server' | 'epg'
  file?: string
  id?: string
  name?: string
  address?: string
  mediaType?: string
  desc?: string
}

// NetcastHub's source list: what can be done with each source. `fetch` means
// Netcast has not downloaded the list and DreamHub loads it from the source's
// own address; `waiting` and `unsupported` cannot be opened.
export interface NetcastHubSource {
  id: string
  name: string
  desc?: string
  mediaType?: string
  host?: string
  hasLogin?: boolean
  state: 'ready' | 'fetch' | 'waiting' | 'unsupported'
  // The channels play from the page only (Vavoo): no bouquet.
  noBouquet?: boolean
  // How favourites name the provider: "netcast:<id>", or "p:<id>" for a
  // playlist added in the Providers tab (then `id` is the same).
  ref: string
  kind: 'netcast' | 'playlist' | 'xtream' | 'file' | 'streams'
}

// Manage sources: a source with what a person decided about it (docs/IPTV_REWORK.md §5).
export interface IptvSourceSetting {
  ref: string
  hidden?: boolean
  // The ids of the profiles that see it; empty or missing: every profile.
  profiles?: number[]
}

export interface IptvManagedSource extends NetcastHubSource, IptvSourceSetting {}

export interface IptvSourceSettings {
  sources: IptvManagedSource[]
  profiles: { id: number; name: string }[]
}

export interface NetcastHubSources {
  available: boolean
  // The Netcast plugin is on the box (its source files, or failing that its settings).
  installed: boolean
  // "no_sources": installed, but no source file could be found.
  problem?: 'no_sources'
  sources: NetcastHubSource[]
}

// What runs on a channel; times are Unix seconds, UTC.
export interface NetcastProgramme {
  title: string
  start: number
  end: number
}

export interface NetcastNowNext {
  now?: NetcastProgramme
  next?: NetcastProgramme
}

// A guide file as the detail panel names it; the id is a handle, the address
// stays on the server.
export interface IptvGuideSource {
  id: string
  name: string
  // When DreamHub last loaded the file, Unix seconds.
  updatedAt?: number
}

// One channel's programme for a day and a week (the detail panel).
// One source's entry of a channel (docs/IPTV_REWORK.md, "Browsing"): the same
// channel is often in several sources. `streams` counts the entry's streams;
// the addresses never leave the server.
export interface IptvChannelSource {
  provider: string
  providerName: string
  channel: string
  name: string
  group?: string
  guideId?: string
  radio?: boolean
  streams: number
  // The address is no kind of stream a browser plays (rtsp, udp, .ts …): no "Watch here".
  noWeb?: boolean
  // What the channel's own picon is kept under (the logo picker's reference).
  logoRef?: string
}

// What "Watch here" found out about a stream: a relay address when the
// browser can play it, else the reason (ts, encrypted, playlist, other —
// or login, gone, unreachable, blocked, unchecked, error).
export interface IptvWatchResult {
  playable: boolean
  kind?: 'hls' | 'video' | 'audio'
  url?: string
  why?: string
}

// An entry of a bouquet of the box that plays one of the channel's streams.
export interface IptvChannelBouquet {
  bouquet: string
  bouquetName: string
  kind: 'tv' | 'radio'
  ref: string
  name: string
  provider: string
  source: string
  channel: string
  variant?: number
}

export interface IptvChannelSources {
  sources: IptvChannelSource[]
  // The channel was told apart from the others by hand.
  split: boolean
}

export interface IptvChannelGuide {
  programmes: NetcastProgramme[]
  source?: IptvGuideSource
  // The channel was tied to its guide by hand.
  manual?: boolean
  guideChannel?: string
  // Only the box's now/next were found (the channel is in a bouquet).
  fromBox?: boolean
  // Whether the list's channels can be matched by hand at all.
  canMatch: boolean
  loading: boolean
  // How many guide files Netcast has set up.
  sources: number
  // The server's clock, Unix seconds.
  now: number
}

// A channel of a guide file that could be the one.
export interface IptvGuideCandidate {
  source: string
  sourceName: string
  channel: string
  name: string
  now?: NetcastProgramme
}

// What a profile keeps of a Netcast channel on this box; a channel is its
// source's id and its name.
export interface NetcastMark {
  source: string
  channel: string
  favourite?: boolean
  variant?: number
  playedAt?: string
}

// A profile's own state in the IPTV hub (GET /netcast/library): favourites
// with their folders, the channels played last, what it hid.
// A folder's channels read into a list; `missing` names favourites whose
// list is not open or no longer holds them.
export interface IptvFolderList extends IptvList {
  // Favourites whose provider's list was not open, and which providers those are.
  missing: string[]
  missingProviders?: string[]
  // Channels left out because this profile may not see adult groups.
  held?: number
  // channels that are in the folder from more than one provider
  duplicates?: string[]
  // Channels asked for that are not in the list, and why: "not_open" (their source is not open) or "adult".
  leftOut?: { name: string; reason: 'not_open' | 'adult' }[]
}
// Whether the bouquet a folder was made into is in line with the folder.
export interface IptvFolderLink {
  linked: boolean
  state?: 'in_line' | 'differs' | 'unknown' | 'bouquet_gone'
  bouquet?: string
  bouquetRef?: string
  kind?: 'tv' | 'radio'
  new: number
  removed: number
  changed: number
  // The folder's order is not the bouquet's.
  reorder?: boolean
  missing?: string[]
  missingProviders?: string[]
}
export interface IptvFolder {
  id: number
  name: string
}
export interface IptvFavourite {
  provider: string
  channel: string
  name: string
  // 0 is "No folder".
  folderId: number
}
export interface IptvPlay {
  provider: string
  channel: string
  name: string
  variant?: number
  playedAt: string
}
export interface IptvHidden {
  kind: 'channel' | 'group'
  provider: string
  key: string
  name: string
}
export interface IptvLibrary {
  folders: IptvFolder[]
  favourites: IptvFavourite[]
  recent: IptvPlay[]
  hidden: IptvHidden[]
  // The profile may see adult groups (the page still hides them until asked).
  adultAllowed: boolean
}

// ---- AutomationHub (backend/internal/rules, internal/api/rules.go) ----

export type RuleStage = 'notify' | 'propose' | 'run'
export type RuleOp = 'eq' | 'ne' | 'gt' | 'lt' | 'ge' | 'le' | 'in'
// A filter on an event parameter: a scalar (equals), {in: [...]} or {contains: "..."}.
export type RuleMatch = string | number | boolean | { in: (string | number | boolean)[] } | { contains: string }
export type RuleValue = string | number | boolean

export interface RuleCondition {
  read: string
  input?: Record<string, RuleValue>
  field: string
  op: RuleOp
  value: RuleValue | RuleValue[]
  unit?: string
}

// Exactly one of plan, notify, wait.
export interface RuleAction {
  plan?: string
  input?: Record<string, unknown>
  notify?: string
  wait?: number
}

export interface RuleDoc {
  name: string
  trigger: { event?: string; where?: Record<string, RuleMatch>; time?: string }
  conditions: RuleCondition[]
  actions: RuleAction[]
  stage: RuleStage
  limits: { perDay: number; maxChanges: number; maxItems?: number }
}

export interface RuleRunInfo {
  id: number
  at: string
  result: string
  detail?: string
  changes: number
}

export interface StoredRule {
  id: number
  rule: RuleDoc
  enabled: boolean
  pausedReason?: string
  failures: number
  createdAt: string
  updatedAt: string
  runsToday: number
  lastRun?: RuleRunInfo
}

// GET /api/v1/rules/{id}/envelope: everything a person confirms for the run
// stage. The hash is sent back with the confirmation.
export interface RuleEnvelopeCap {
  id: string
  title: string
  extension?: string
  types: string[]
  perm: string
}
export interface RuleEnvelope {
  hash: string
  confirmed: boolean
  runEnabled: boolean
  issues: RuleIssue[]
  envelope: {
    rule: RuleDoc
    capabilities: RuleEnvelopeCap[]
    ceilings: { perDay: number; maxChanges: number; maxItems: number; perHour: number; minIntervalSeconds: number; extensionPerHour: number; extensionPerDay: number }
  }
}

// A JSON-schema subset (capability.Schema.JSON()).
export interface CapSchema {
  type: 'object' | 'string' | 'integer' | 'number' | 'boolean' | 'array'
  description?: string
  properties?: Record<string, CapSchema>
  required?: string[]
  items?: CapSchema
  enum?: string[]
  minimum?: number
  maximum?: number
  maxLength?: number
  maxItems?: number
}

// GET /api/v1/rules/catalog: what this profile can put in a rule.
export interface RuleCapability {
  id: string
  kind: 'read' | 'event' | 'plan'
  hub: string
  title: string
  description: string
  input?: CapSchema
  output?: CapSchema
}

export interface RuleIssue {
  path: string
  message: string
}

export interface DryRunCondition {
  index: number
  read: string
  field: string
  op: RuleOp
  holds: boolean
  seen?: unknown
  note?: string
}

export interface DryRunPlanned {
  plans?: { index: number; capability: string; changes: number; error?: string; plan?: Plan }[]
  notices?: { index: number; text: string }[]
  waits?: number[]
  problem?: string
  limits?: string[]
}

export interface RuleDryRun {
  invalid?: RuleIssue[]
  next?: string[]
  events?: { at: string; matched: boolean; params: Record<string, unknown>; planned?: DryRunPlanned }[]
  matched: number
  conditions?: DryRunCondition[]
  conditionsHold: boolean
  wouldTrigger: boolean
  planned?: DryRunPlanned
  limits?: string[]
}

// backend/internal/agent: the built-in assistant (the Discovery "Ask" tab,
// permission assistant.use). Steps, sources and every text come from the box
// or the model: show them as plain text.
export type AskState =
  | 'answered'
  | 'refused'
  | 'empty'
  | 'bad_tool_call'
  | 'step_limit'
  | 'question_budget'
  | 'daily_budget'
  | 'timeout'
  | 'cancelled'
  | 'unavailable'
  | 'provider_auth'
  | 'provider_limit'
  | 'provider_error'

export interface AskTurn {
  role: 'user' | 'assistant'
  text: string
}

export interface AskStep {
  capability: string
  title: string // the catalog's English title
  kind: 'read' | 'plan'
  ok: boolean
  code?: string
}

export interface AskSource {
  capability: string
  kind: 'recording' | 'timer' | 'programme' | 'series'
  title: string
  detail?: string
  time?: number // unix seconds
}

export interface AskProposalRef {
  id: number
  capability: string
  title: string
}

export interface AskAnswer {
  state: AskState
  text: string
  truncated?: boolean
  steps: AskStep[]
  sources: AskSource[]
  proposals: AskProposalRef[]
  moreSources?: number
  tokensUsed: number
}

export interface AssistantStatus {
  configured: boolean
  budgetUsed: number
  budgetLimit: number
  busy: boolean
  capabilities: number
}

// The user guide, cut into chapters and sections (GET /api/v1/help); the Help panel draws it.
export interface HelpSection {
  id: string
  title: string
  body: string
}
export interface HelpChapter {
  id: string
  title: string
  sections: HelpSection[]
}
export interface HelpGuide {
  lang: string
  title: string
  chapters: HelpChapter[]
}

// The scheme editor's live preview (POST /media/naming/preview, docs/RENAME_PLAN.md R7).
export interface NamingSchemes {
  movie: string
  episode: string
  folderMovie: string
  folderEpisode: string
}
export interface NamingPreset extends NamingSchemes {
  id: string // default | plex | kodi | ams
}
export interface NamingSample {
  path?: string
  kind: 'episode' | 'movie'
  before?: string
  after: string
  folder?: string
}
export interface NamingPreview {
  errors: Partial<Record<keyof NamingSchemes, string>>
  presets: NamingPreset[]
  examples: NamingSample[]
  available: boolean
  samples: NamingSample[]
}

// GET /api/v1/tls: the box's HTTPS port and the CA to trust on a device
// (docs/PLAN_LIVE_TV.md, L5). Nothing in it is secret.
export interface TlsInfo {
  enabled: boolean
  // enabled, but the box has no certificate yet (its clock is not set).
  ready?: boolean
  port?: string
  // This request came in over HTTPS.
  secure?: boolean
  ca?: {
    fingerprint: string
    notAfter: string
    addresses: string[]
    names: string[]
    leafNotAfter: string
  }
}

/** One box in a feed and which of its bouquets the feed carries. */
export interface StreamFeedBox {
  box: string
  /** Bouquet references; empty means every bouquet. */
  bouquets: string[]
  /** host[:port] the box's streams are written with; empty: the box's address as an IP. */
  streamAddress?: string
}

/** When a feed's file was last read, and by which player (its User-Agent). */
export interface StreamFeedFetch {
  at?: string
  agent?: string
}

/**
 * A saved selection of channels and guide for other players. Its URLs are
 * `/feeds/<key>/playlist.m3u`, `epg.xml` and `epg.xml.gz`; the key is the
 * credential.
 */
export interface StreamFeed {
  id: number
  key: string
  name: string
  addressMode: 'auto' | 'lan' | 'own'
  address: string
  boxes: StreamFeedBox[]
  guideDays: 1 | 3 | 7
  maxStreams: number
  enrich: boolean
  /** How the playlist reaches the box's streams: port 8001 directly, a redirect there, or relayed through DreamHub. */
  streamVia: 'box' | 'redirect' | 'relay'
  /** The box's radio stations as well: every radio bouquet with "all bouquets", else the chosen radio bouquets. */
  radio: boolean
  /** Switch a box that is off on (Wake-on-LAN) when a player asks for a stream through DreamHub. */
  wake: boolean
  /** The boxes' recordings as films and series in the Xtream account. */
  recordings: boolean
  /** The feed's network tuner also at the root of DreamHub's tuner port, without the key (one feed at most). */
  tunerPort: boolean
  createdAt: string
  lastFetch: { playlist: StreamFeedFetch; epg: StreamFeedFetch }
}

/** What a feed holds now (GET /api/v1/stream/feeds/{id}/status), from the cache. */
export interface StreamFeedStatus {
  ready: boolean
  channels: number
  /** Of channels, the radio stations. */
  radio: number
  withoutGuide: number
  skipped: number
  /** Films and episodes in the Xtream account, and the series they make. */
  recordings: number
  series: number
  boxes: { box: string; name: string; ready: boolean; online: boolean; wake: boolean; at?: string; missing?: string[] }[]
  /** The dedicated tuner port; absent when it is switched off in DreamHub's configuration. */
  tunerPort?: { port: number; listening: boolean; failed: boolean }
}

export type StreamFeedInput = Pick<StreamFeed, 'name' | 'addressMode' | 'address' | 'boxes' | 'guideDays' | 'maxStreams' | 'enrich' | 'streamVia' | 'radio' | 'wake' | 'recordings' | 'tunerPort'>

// --- The library hub (docs/PLAN_LIBRARY.md; /api/v1/library/…) ---

/** One media server as the library hub knows it (Plex, Jellyfin or Emby). */
export interface LibraryInstance {
  id: string
  /** Not yet answered once: the server has no id of its own yet. */
  pending?: boolean
  slot: string
  kind: 'plex' | 'jellyfin' | 'emby'
  dialect?: string
  name: string
  online: boolean
  error?: string
  playOnBox?: boolean
  /** Films and series in the index. */
  items: number
  syncedAt?: number
  indexError?: string
}

/** What the edit form of a server shows (`GET /library/instances/{id}/settings`); the key only as "set". */
export interface LibraryInstanceSettings {
  id?: string
  slot: string
  kind: 'plex' | 'jellyfin'
  dialect?: string
  name: string
  url: string
  fallbackUrls: string[]
  userId?: string
  libraries: string[]
  playOnBox: boolean
  keySet: boolean
}

/** The details of a server for the add and change previews; a field left out stays as it is. */
export interface LibraryInstanceBody {
  op?: 'edit' | 'remove'
  kind?: 'plex' | 'jellyfin'
  name?: string
  url?: string
  fallbackUrls?: string[]
  secret?: string
  userId?: string
  dialect?: string
  libraries?: string[]
  playOnBox?: boolean
}

/** One library (section) of a server, as the index knows it. */
export interface LibrarySection {
  instance: string
  id: string
  title: string
  kind: 'movie' | 'show' | 'music'
  selected: boolean
  items: number
  syncedAt: number
}

export interface LibraryAccount {
  id: string
  name: string
}

/** A film or series as the paged list gives it (the index's row). */
export interface LibraryRow {
  instance: string
  ref: string
  kind: 'film' | 'series'
  title: string
  year?: number
  addedAt?: number
  rating?: number
  duration?: number
  watched?: boolean
  /** Where this server's copy was stopped, in ms. */
  viewOffset?: number
  leafCount?: number
  viewedLeafCount?: number
  childCount?: number
  titleKey?: string
  section?: string
  poster?: string
  backdrop?: string
  logo?: string
  /** Every server the title is on (a merged list); the row itself is the first. */
  sources?: LibrarySourceRef[]
  /** Set on a recording of the box (`instance` starts with `box-`): how sure the match is and where to open it. */
  box?: LibraryBoxInfo
}

/** What a list adds to a box's recording. A recording is at best probable. */
export interface LibraryBoxInfo {
  certainty: 'probable'
  via?: 'marker' | 'text' | 'lookup'
  folder?: string
  files: number
  size?: number
}

/** How many of the box's recordings are in the library (`GET /library/box`). */
export interface LibraryBoxView {
  instance: string
  available: boolean
  entries: number
  recordings: number
  unmatched: number
  /** Why: unknown (no sign of a film or series), film_open, stub, no_title. */
  unmatchedBy?: Record<string, number>
  syncedAt?: number
  /** The plugins on the receiver as sources (counts only), and what went out to TMDB. */
  plugin?: LibraryPluginStatus
  outside?: LibraryOutsideCounts
}

export interface LibraryPluginStatus {
  enabled: boolean
  /** ok, absent, unsupported, busy, off */
  state: string
  reason?: string
  checked: number
  found: number
  ambiguous: number
  asked: number
  denied: number
  lastError?: string
  lastSuccess?: number
  /** When the plugin's file was last written (the file's age, not a title's). */
  fileModified?: number
  dreamMediaInfo?: { available: boolean; fileModified?: number }
}

export interface LibraryOutsideCounts {
  search: number
  details: number
  episodes: number
  images: number
  other: number
  errors: number
}

/** One box as a source of the library (`GET /api/v1/library/boxes`). */
export interface LibraryBoxSource {
  id: string
  name: string
  /** The instance id of its recordings in the index (`box-<id>`). */
  instance: string
  /** DreamHub runs on the box; a Basic box is read through its web interface and may lack fields. */
  full: boolean
  selected: boolean
  /** The household's switch; the selected box is always shown. */
  shown: boolean
  online: boolean
  syncedAt?: number
  entries: number
  recordings: number
  unmatched: number
  /** Shown but not reachable: the library lists the last known state. */
  stale?: boolean
  /** Switched on, but past the limit of boxes the library lists at once. */
  capped?: boolean
}

/** One server a merged title is on. */
export interface LibrarySourceRef {
  instance: string
  ref: string
  watched?: boolean
}

/** The titles that are one entry with an item (`GET …/items/{ref}/sources`). */
export interface LibrarySources {
  sources: LibraryRow[]
  /** The person has corrected this item's match. */
  corrected: boolean
}

/** One recording of a box entry. */
export interface LibraryBoxRec {
  path: string
  title: string
  text?: string
  time: number
  size: number
  duration?: number
  season?: number
  episode?: number
  seen?: boolean
  /** Seconds into it where the box's player stopped, when left part-way. */
  started?: number
}

/** A recording of the box that is in no library entry, and why. */
export interface LibraryBoxLeft {
  path: string
  folder: string
  title: string
  time: number
  reason: 'unknown' | 'film_open' | 'stub' | 'no_title'
}

/** The page of one recognised recording title of the box (`GET /library/box/items/{ref}`). */
export interface LibraryBoxPage {
  item: LibraryRow
  recordings: LibraryBoxRec[]
  also: { instance: string; ref: string; kind: string; name: string }[]
  box: string
}

/** Which server has each episode of a merged series (`GET …/items/{ref}/episodes`). */
export interface LibraryEpisodePresence {
  servers: { instance: string; name: string; kind: string; status: 'ok' | 'offline' | 'no_right' | 'error' }[]
  /** The box has recordings of the series. */
  box: boolean
  /** Recordings of the box whose episode the guide text does not name. */
  boxLoose?: number
  episodes: {
    season: number
    index: number
    title?: string
    on: { instance: string; ref: string; watched?: boolean; size?: number; resolution?: string; time?: number; duration?: number; viewOffset?: number }[]
    /** The guide's description and picture (a TMDB image path). */
    overview?: string
    still?: string
    /** The server's own summary and length (minutes). */
    summary?: string
    minutes?: number
    /** From the metadata source: first broadcast (YYYY-MM-DD, UTC) and "aired, on no server". */
    airDate?: string
    missing?: boolean
  }[]
  /** The fallback chain of episode sources and how each went. */
  chain?: { name: 'serienrecorder' | 'tmdb' | 'tvmaze' | 'omdb' | 'servers'; status: 'used' | 'not_connected' | 'not_found' | 'skipped' | 'no_list' | 'unavailable' }[]
  /** The source whose episode list is shown ('' = none). */
  guide?: string
  /** A daily series has no season arithmetic. */
  daily?: boolean
  /** Aired earlier than a week ago and on no server. */
  missing?: number
  /** Aired within the last week and on no server. */
  fresh?: number
}

/** The person's follow of a series (`GET …/items/{ref}/follow`). */
export interface LibraryFollow {
  titleKey: string
  instance: string
  ref: string
  title: string
  level: 'remember' | 'tell' | 'suggest'
  daily?: boolean
  paused?: boolean
  recordBox?: string
  createdAt: number
  updatedAt: number
}

/** A follow with what the library knows of it now (`GET /api/v1/library/follows`). */
export interface LibraryFollowView extends LibraryFollow {
  sources: { instance: string; ref: string; watched?: boolean }[]
  poster?: string
  unwatched?: number
  onBox?: boolean
  /** Derived on every read, never stored. */
  notes: { code: 'unwatched' | 'box_quiet' | 'source_gone'; n?: number }[]
}

/** A remembered title with where it is now (`GET /api/v1/library/watchlist`); the places are derived on every read. */
export interface LibraryWatchEntry {
  titleKey: string
  kind: 'film' | 'series'
  title: string
  year?: number
  ids?: string[]
  source?: string
  createdAt: number
  sources: { instance: string; ref: string; watched?: boolean }[]
  /** The first server entry, to open. */
  where?: { instance: string; ref: string }
  onBox?: boolean
  /** The box's recording title, to open when no server has the title. */
  box?: { instance: string; ref: string }
  poster?: string
}

/** The request manager's view (`GET /api/v1/library/requests`): set up or not, answering or not, a state per title. */
export type LibraryRequestState = 'none' | 'pending' | 'processing' | 'partial' | 'available' | 'declined'
export interface LibraryRequests {
  configured: boolean
  available: boolean
  states: Record<string, LibraryRequestState>
}

/** The state of one request in the Requests tab: the request's own status and the title's, in one word. */
export type LibraryRequestRowState = 'waiting' | 'approved' | 'processing' | 'partial' | 'available' | 'declined' | 'failed'
/** One row of `GET /api/v1/library/requests/list`. A title that is not named yet has no `title`. */
export interface LibraryRequestRow {
  id: number
  kind: 'film' | 'series'
  tmdb: number
  title?: string
  year?: number
  /** A TMDB picture path, shown through `GET /api/v1/library/image?instance=tmdb`. */
  poster?: string
  state: LibraryRequestRowState
  /** Why it was declined, as the manager words it. */
  reason?: string
  seasons?: number[]
  /** Last change, Unix seconds UTC. */
  at: number
  key?: string
  /** Asked for through DreamHub (not in the manager's own app). */
  viaDreamHub?: boolean
  /** The library entry of a title that has arrived. */
  library?: { instance: string; ref: string }
  ids: string[]
}
export interface LibraryRequestList {
  configured: boolean
  available: boolean
  /** The rows are the last answer; the manager does not answer now. */
  stale: boolean
  rejected?: boolean
  page: number
  totalPages: number
  total: number
  items: LibraryRequestRow[]
}

/** One title found outside the library (`GET /api/v1/library/discover`). */
export interface LibraryDiscoverItem {
  kind: 'film' | 'series'
  tmdb: number
  title: string
  year?: number
  overview?: string
  /** A TMDB picture path, shown through `GET /api/v1/library/image?instance=tmdb`. */
  poster?: string
  state: LibraryRequestState
  /** The watchlist key and ids, so the heart works on it. */
  key: string
  ids: string[]
}
export interface LibraryDiscover {
  configured: boolean
  available: boolean
  /** The items are the last answer of the same search; the manager does not answer now. */
  stale: boolean
  page: number
  totalPages: number
  items: LibraryDiscoverItem[]
}

/** What to remember: a library entry, or a title from elsewhere. */
export type LibraryWatchBody =
  | { instance: string; ref: string; source?: string }
  | { kind: 'film' | 'series'; title: string; year?: number; ids?: string[]; source?: string }

/** One coming broadcast of a series (`GET …/items/{ref}/programme`); times are Unix seconds, UTC. */
export interface LibraryProgrammeEvent {
  eventId: number
  serviceReference: string
  serviceName: string
  title: string
  description?: string
  /** Read from the guide text where it names them. */
  season?: number
  episode?: number
  /** The guide's description, when a source knows the episode. */
  overview?: string
  begin: number
  end: number
  /** A timer already covers it. */
  timer?: 'planned'
}

/** SerienRecorder's marker for a series on the selected box. */
export interface LibraryMarker {
  /** False when the box has no SerienRecorder or it does not answer. */
  available: boolean
  /** True only for the plugin API version the writes are known for. */
  writable: boolean
  marker: { id?: number; name: string; fsid: string; active: boolean; channels?: string; seasons?: string; numberOfRecords: number } | null
}

export type LibraryMarkerAction = 'pause' | 'resume' | 'create' | 'remove'

export interface LibraryProgramme {
  /** False when the box cannot be asked. */
  available: boolean
  events: LibraryProgrammeEvent[]
}

export type LibraryLinkOp = 'link' | 'split' | 'reset'

export interface LibraryPage {
  items: LibraryRow[]
  /** Opaque cursor for the next page; absent on the last one. */
  next?: string
  total: number
  /** Titles a genre, age, runtime or rating filter left out because they have no such data. */
  hidden?: number
  meta: { instance: string; syncedAt?: number; items: number }[]
}

/** One entry of the shared *Continue* list (a film or an episode, as a server gives it). */
export interface LibraryContinueItem {
  instance: string
  ref: string
  type: 'movie' | 'show' | 'season' | 'episode'
  title: string
  showRef?: string
  seasonRef?: string
  showTitle?: string
  parentIndex?: number
  index?: number
  duration?: number
  viewOffset?: number
  lastViewedAt?: number
  /** The server's picture of it, as the server's driver names it (capitalised, as on the film page). */
  poster?: { Kind: string; Ref: string }
  /** The same title's position on other servers (one merged entry). */
  also?: { instance: string; ref: string; viewOffset?: number; lastViewedAt?: number }[]
}

export interface LibraryContinue {
  items: LibraryContinueItem[]
  syncedAt?: number
}

export interface LibraryItemQuery {
  tab?: 'films' | 'series'
  instance?: string
  sort?: string
  after?: string
  limit?: number
  genre?: string
  watched?: string
  q?: string
  /** `1` keeps only titles present more than once. */
  multi?: string
  /** The Mediathek filters: comma-separated lists (any of), see `GET /library/items`. */
  genres?: string
  places?: string
  ages?: string
  runtimes?: string
  ratingMin?: number
  added?: string
  yearFrom?: number
  yearTo?: number
}

/** `GET /api/v1/library/facets`: the counts behind the filter chips. */
export interface LibraryFacets {
  instances: Record<string, number>
  genres: { name: string; count: number }[]
  ages: Record<string, number>
  runtimes: Record<string, number>
  yearMin?: number
  yearMax?: number
}

/** One file of a version, as the library hub names it (the Go struct has no tags). */
export interface LibraryPart {
  Ref: string
  File?: string
  Size?: number
  Container?: string
}

/** One way to play an item (a film can have several files). */
export interface LibraryVersion {
  ID: string
  Container?: string
  VideoCodec?: string
  AudioCodec?: string
  AudioChannels?: number
  Resolution?: string
  Bitrate?: number
  Parts?: LibraryPart[]
}

/** One film, series, season or episode of one server, in the common shape (`GET /library/instances/{id}/items/{ref}`). */
export interface LibraryFilm {
  instance: string
  ref: string
  type: 'movie' | 'show' | 'season' | 'episode'
  title: string
  ids?: string[]
  showRef?: string
  showTitle?: string
  year?: number
  summary?: string
  genres?: string[]
  rating?: number
  contentRating?: string
  duration?: number
  viewCount?: number
  viewOffset?: number
  watched?: boolean
  poster?: { Kind: string; Ref: string }
  backdrop?: { Kind: string; Ref: string }
  logo?: { Kind: string; Ref: string }
  versions?: LibraryVersion[]
  seasonRef?: string
  seasonTitle?: string
  index?: number
  parentIndex?: number
  aired?: string
  leafCount?: number
  viewedLeafCount?: number
  childCount?: number
  lastViewedAt?: number
}

/** `GET /tv/photo-albums`: the albums of the photo server and whether the TV shows each. */
export interface PhotoAlbumChoice {
  id: string
  name: string
  count: number
  selected: boolean
}
// A tile start page B of the TV can show (GET /api/v1/tv/start-tiles).
export interface TvStartTile {
  id: string
  kind: 'recording' | 'evening' | 'app' | 'phone' | 'target'
  titles?: Record<string, string>
  /** Off until the setting names it (the phone tile). */
  optional?: boolean
  /** A shortcut whose page is not in this box's menu is false. */
  available?: boolean
}
export interface PhotoAlbumsAnswer {
  configured: boolean
  ok: boolean
  code?: string
  albums: PhotoAlbumChoice[]
  /** What the TV timeline reads: the chosen albums or the whole library. */
  scope?: 'albums' | 'library'
}

// The values of a timer that an edit can change (POST /api/v1/timers/change/plan);
// what is left out stays as it is.
export interface TimerChange {
  serviceReference?: string
  begin?: number
  end?: number
  name?: string
  description?: string
  location?: string
  tags?: string
  afterEvent?: string
  repeated?: number
  disabled?: boolean
}

// SerienRecorder's seasons rule (backend serienrecorder.SeasonChoice): every
// season, from season n on (from episode m of it), specials only; "manual"
// is a hand-made list made in the plugin itself and is only ever read.
export interface SeasonChoice {
  mode: 'all' | 'from' | 'specials' | 'manual'
  from?: number
  episode?: number
  seasons?: number[]
}

// One optional rule of a marker: `enabled: false` means the plugin's own setting applies.
export interface RuleOption<T = unknown> {
  enabled: boolean
  value: T
  available?: boolean
}

// GET /api/v1/library/markers/{fsid}/rules — `settings` is the plugin's
// markersettings as it is (backend keeps it whole; see lib/markerRules.ts).
export interface MarkerRules {
  writable: boolean
  marker: { id: number; name: string; fsid: string; active: boolean; info: string }
  settings: Record<string, any>
  seasons: SeasonChoice
  channels: string[]
}

export interface MarkerRulesChange {
  settings?: Record<string, unknown>
  seasons?: SeasonChoice
  channels?: string[]
  active?: boolean
}

// backend/internal/hubs.entryInfo — what a bouquet entry is, for editing it.
export interface EntryInfo {
  bouquet: string
  ref: string
  name?: string
  // The bouquet no longer holds the entry.
  gone?: boolean
  kind?: 'iptv' | 'netcast' | 'tuner'
  // Why it cannot be re-addressed; empty for an internet entry.
  locked?: 'netcast' | 'tuner' | ''
  type?: number
  // The address without login, query and fragment; the full one never comes.
  address?: string
  hasLogin?: boolean
  vavoo?: boolean
  guide?: { ref: string; name: string; hd?: boolean }
  guideUnknown?: boolean
  identity?: LogoIdentity
  // The other bouquets that hold this very entry.
  usedIn: { bouquet: string; bouquetName: string; name: string }[]
  timers: number
}

export interface EntryGuideProposal {
  bouquet: string
  ref: string
  name: string
  current?: IptvTwin
  sure?: IptvTwin
  candidates: IptvTwin[]
}

// One entry to change: a new address, a service type (4097 or 1) and/or a
// guide (a channel of the box; '' takes the guide away).
// R5: pictures that reach the TV.
export type LogoIdentity = 'tuner' | 'own' | 'twin' | 'shared'
export interface LogoSaved {
  saved: boolean
  applied: 'written' | 'remote' | 'shared' | 'twin' | 'failed'
  set: string
  identity: LogoIdentity
}
export interface LogoSetsAnswer {
  sets: string[]
  custom: boolean
  identity: LogoIdentity
  active?: string
  applied?: boolean
  missing?: boolean
}
export interface LogoActive {
  set: { name: string; path: string; source: 'gemini' | 'standard' | 'chosen' } | null
  local: boolean
  applied: number
  missing: number
}

export interface EntryEdit {
  bouquet: string
  ref: string
  own?: boolean
  url?: string
  type?: number
  guide?: string
}

// Export and import of one bouquet (B4) and tidying up (B5).
export type TransferFormat = 'bouquet' | 'm3u' | 'csv'

// POST /channels/bouquets/export: the file's text and what was done to it.
export interface BouquetExport {
  filename: string
  mime: string
  content: string
  format: TransferFormat
  entries: number
  headings: number
  // Channels the format cannot carry (a tuner channel in an M3U list).
  left: number
  streams: number
  // Addresses whose login was hidden; addresses that still carry a query.
  masked: number
  unchecked: number
  full: boolean
}

export interface ImportCounts {
  total: number
  new: number
  already: number
  unknown: number
  invalid: number
  twice: number
  headings: number
  masked: number
  streams: number
}

export interface ImportSkip {
  name?: string
  reason: 'unknown' | 'in_bouquet' | 'duplicate' | 'scheme' | 'invalid' | 'nested'
  line?: number
}

export interface ImportPlan {
  plan: Plan
  counts: ImportCounts
  skipped: ImportSkip[]
  format: TransferFormat
}

export interface TidyEntry {
  ref: string
  name: string
  position: number
  host?: string
  keep: boolean
}

export interface TidyGroup {
  reason: 'reference' | 'address' | 'name'
  bouquet: string
  bouquetName: string
  entries: TidyEntry[]
}


// backend/internal/mediainfo.Info, from GET /api/v1/media/info?path=.
export interface MediaStream {
  kind: 'video' | 'audio' | 'subtitle' | 'data'
  codec?: string
  width?: number
  height?: number
  language?: string
  channels?: number
  default?: boolean
}
export interface MediaInfo {
  container?: string
  duration?: number // seconds, 0 or absent when the file does not say
  bitRate?: number // bits per second
  streams: MediaStream[]
}
