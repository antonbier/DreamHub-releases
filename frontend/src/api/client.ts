// Thin fetch wrapper for /api/v1 — see backend/README.md, "API so far".
//
// - Every mutating request carries the CSRF header the backend requires
//   (X-DreamHub-Request); GET/HEAD don't need it.
// - Same-origin only: the frontend is served by the same Go binary it talks
//   to (go:embed), so no base URL or CORS handling is needed.
// - Errors follow the backend's envelope: {"error": {code, message,
//   requestId, details}}. ApiError carries the code (for the UI to
//   translate) and requestId (for support/logs), never the English message.
// - When Basic Auth credentials are on hand (authState.ts, set by
//   useAuth.ts's login()), every request carries them; a 401 from any
//   endpoint means they're gone or wrong, so they're dropped and the app
//   falls back to the login screen — see App.vue.
import { shallowRef } from 'vue'
import { authHeaders, handleUnauthorized } from './authState'
import { withBox } from '@/lib/box'
import type {
  BouquetDraftBody,
  ChannelAccess,
  TlsInfo,
  StreamFeed,
  StreamFeedInput,
  StreamFeedStatus,
  AskAnswer,
  AskTurn,
  AssistantStatus,
  AiStatus,
  AiTestResult,
  RuleCapability,
  RuleDoc,
  RuleDryRun,
  RuleEnvelope,
  RuleRunInfo,
  StoredRule,
  TunerState,
  AdminFeed,
  AdminPackage,
  PackageCategory,
  DockerSetupState,
  DockerSetupStep,
  PackageRun,
  PackageStep,
  AdminScript,
  ExtensionCard,
  DeclExtension,
  DeclProbe,
  ExtensionSetting,
  LogoResult,
  LogoSaved,
  LogoSetsAnswer,
  LogoActive,
  AppStorageChoice,
  CatalogApp,
  InstallRequest,
  ParsedApp,
  AppSearchResult,
  AppManifest,
  AppConsoleStatus,
  InstalledApp,
  AppEditView,
  UnusedImages,
  UpdatePlan,
  UpdatesView,
  AdScanResult,
  BouquetEntry,
  ChannelBackup,
  SatelliteRow,
  Transponder,
  ChannelSyncResult,
  GuideCoverage,
  GuideSource,
  IptvCompare,
  IptvList,
  IptvPlanResult,
  IptvProbe,
  IptvProvider,
  IptvStreamBody,
  IptvStreamResult,
  IptvSource,
  IptvTwinHit,
  EntryEdit,
  BouquetExport,
  ImportPlan,
  TidyGroup,
  TransferFormat,
  EntryGuideProposal,
  EntryInfo,
  IptvTwinSuggestion,
  IptvLook, IptvGuideState,
  NetcastPlanBody,
  NetcastHubSources,
  NetcastMark,
  IptvFolder,
  IptvFolderLink,
  IptvFolderList,
  IptvLibrary,
  IptvChannelGuide,
  IptvChannelBouquet,
  IptvSourceSetting,
  IptvSourceSettings,
  IptvChannelSources,
  IptvWatchResult,
  IptvGuideCandidate,
  NetcastNowNext,
  NetcastSources,
  RepoListing,
  DraftEntry,
  ChannelBouquet,
  ChannelInfo,
  ChannelSatellite,
  ChannelIssue,
  VavooProxyStatus,
  Job,
  PiconSet,
  BoxDetected,
  BoxInfo,
  BoxWakeResult,
  BoxInput,
  BoxStatus,
  PairingCode,
  Profile,
  ProfileInput,
  ProfileList,
  ApiToken,
  ApiTokenKind,
  CapabilityInfo,
  AutoTimers,
  BatchAIAnswer,
  BatchJellyfinScan,
  BatchPlexScan,
  BatchRenameItem,
  ShowHit,
  UndoBatch,
  MediaFolders,
  FolderContents,
  MoveItem,
  UndoItem,
  CurrentService,
  SelfTestReport,
  ServiceUnit,
  ScriptRun,
  TerminalStatus,
  CoverItem,
  KodiItem,
  KodiShow,
  NamingPreview,
  NamingSchemes,
  BackupFile,
  SealedBackupFile,
  BackupSecretsChoice,
  IncomingTakeover,
  TakeoverPending,
  TakeoverTicket,
  BackupSectionsList,
  StoredBackup,
  RestorableApp,
  ConnectorState,
  MediaFolder,
  NameSuggestion,
  SuggestionSource,
  SimulatedTimer,
  TrashItem,
  MediaInfo,
  Bouquet,
  ChangeEntry,
  ChannelSchedule,
  CrashLog,
  CreatedApiToken,
  Proposal,
  ProposalReview,
  DashboardLayout,
  DeviceInfo,
  HelpGuide,
  EPGEvent,
  TunerSignal,
  BoxSetting,
  BoxSettingChangeRequest,
  BoxSettingCompareRow,
  BoxSettingEverydayGroup,
  BoxSettingHit,
  BoxSettingSection,
  BoxSettingsOverview,
  ContinueItem,
  Favourite,
  FavouriteKind,
  RecentRecording,
  Disk,
  DiscoveryStatus,
  EnrichExtras,
  EnrichInfo,
  EnrichQuery,
  HealthInfo,
  PhotoAlbumsAnswer,
  TvStartTile,
  HubStatus,
  LogEntry,
  LogLevel,
  Navigation,
  Notification,
  Plan,
  SelfUpdateRelease,
  SelfUpdateView,
  NowNext,
  Recommendation,
  SeriesToContinue,
  SavedPicks,
  SearchResult,
  SeriesDetail,
  TasteCounts,
  TasteProfile,
  SeriesMarker,
  SettingsView,
  Timer,
  TimerChange,
  SeasonChoice,
  MarkerRules,
  MarkerRulesChange,
  UpcomingEpisode,
  ViewQuery,
  ViewResult,
  ViewSource,
  WhoAmI,
  JellyfinItem,
  JellyfinLibrary,
  JellyfinStatus,
  JellyfinUser,
  LibraryBoxLeft,
  LibraryBoxPage,
  LibraryBoxSource,
  LibraryBoxView,
  LibraryContinue,
  LibraryFilm,
  LibraryInstance,
  LibraryInstanceBody,
  LibraryInstanceSettings,
  LibrarySection,
  LibraryAccount,
  LibraryItemQuery,
  LibraryFacets,
  LibraryLinkOp,
  LibraryPage,
  LibrarySources,
  LibraryEpisodePresence,
  LibraryFollow,
  LibraryFollowView,
  LibraryDiscover,
  LibraryRequestList,
  LibraryRequests,
  LibraryWatchBody,
  LibraryWatchEntry,
  LibraryMarker,
  LibraryMarkerAction,
  LibraryProgramme,
  PlexItem,
  PlexLibrary,
  PlexMeta,
  PlexPin,
  PlexServerChoice,
  PlexStatus,
  SeriesSearch,
} from './types'

/** The answer of the phone's poll: pending until the TV answered; `pin` asks for the profile's PIN; the token comes once. */
export interface TvPairSession {
  state: 'pending' | 'confirmed' | 'denied' | 'expired'
  pin?: boolean
  token?: string
  profile?: { id: number; name: string; role: string }
  expiresIn?: number
}

export class ApiError extends Error {
  code: string
  status: number
  requestId?: string
  details?: Record<string, { code: string; params?: Record<string, unknown> }>

  constructor(
    status: number,
    code: string,
    message: string,
    requestId?: string,
    details?: Record<string, { code: string; params?: Record<string, unknown> }>,
  ) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.requestId = requestId
    this.details = details
  }
}

const CSRF_HEADER = 'X-DreamHub-Request'

// The most recent failed request, for the plain-language "couldn't load"
// hints (src/composables/useFriendlyError.ts): most views only keep a
// "failed" flag, this says why.
export const lastError = shallowRef<ApiError | null>(null)

function failed(err: ApiError): ApiError {
  lastError.value = err
  return err
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = {}
  if (method !== 'GET' && method !== 'HEAD') {
    headers[CSRF_HEADER] = '1'
  }
  const raw = body instanceof Blob // an uploaded picture: sent as it is
  if (body !== undefined) {
    headers['Content-Type'] = raw ? body.type || 'application/octet-stream' : 'application/json'
  }
  Object.assign(headers, authHeaders())

  let res: Response
  try {
    res = await fetch(withBox(path), {
      method,
      headers,
      body: body === undefined ? undefined : raw ? body : JSON.stringify(body),
      signal,
    })
  } catch (err) {
    // Network failure (backend unreachable) — no HTTP response at all.
    throw failed(new ApiError(0, 'network_error', err instanceof Error ? err.message : String(err)))
  }

  if (res.status === 204) {
    return undefined as T
  }

  const requestId = res.headers.get('X-Request-ID') ?? undefined
  let json: unknown
  try {
    json = await res.json()
  } catch {
    json = undefined
  }

  if (res.status === 401) {
    // Wrong, revoked or (for a request sent before any login) simply
    // absent credentials — the login screen decides next; or no profile
    // chosen on this device — the profile picker does.
    handleUnauthorized((json as { error?: { code?: string } })?.error?.code)
  }

  if (!res.ok) {
    const envelope = (json as { error?: { code?: string; message?: string; details?: ApiError['details'] } })?.error
    throw failed(
      new ApiError(res.status, envelope?.code ?? 'unknown', envelope?.message ?? res.statusText, requestId, envelope?.details),
    )
  }
  return json as T
}

// For binary responses (ControlHub's screenshot). Fetched rather than
// set as a plain <img src> so it carries the same Authorization header as
// every other request — an <img> can't, and would just 401 with auth on.
async function requestBlob(path: string): Promise<Blob> {
  const headers = authHeaders()
  let res: Response
  try {
    res = await fetch(withBox(path), { headers, cache: 'no-store' })
  } catch (err) {
    throw failed(new ApiError(0, 'network_error', err instanceof Error ? err.message : String(err)))
  }
  // 204: the thing asked for has no picture (a channel without a logo). It
  // is an answer, not a failure — the browser logs no error for it.
  if (res.status === 204) throw new ApiError(404, 'not_found', 'no picture')
  if (!res.ok) {
    let envelope: { code?: string; message?: string } | undefined
    try {
      envelope = ((await res.json()) as { error?: typeof envelope })?.error
    } catch {
      envelope = undefined
    }
    if (res.status === 401) handleUnauthorized(envelope?.code)
    throw failed(new ApiError(res.status, envelope?.code ?? 'unknown', envelope?.message ?? res.statusText, res.headers.get('X-Request-ID') ?? undefined))
  }
  return res.blob()
}

// The reference to put in a display URL (a channel's logo). A plain DVB
// service reference is sent as it is. An IPTV one carries the stream address
// after its ten fields — possibly with rtsp://user:pass@host — and that must
// not end up in a URL (address bar, proxies, logs): only the ten fields go,
// the channel's name (sent alongside) tells channels apart. Choosing or
// removing a logo still sends the full reference; the box hashes the tail.
export function displayRef(ref: string): string {
  const parts = ref.split(':')
  if (parts.length <= 10) return ref
  const tail = parts.slice(10).join(':')
  if (!tail.includes('//') && !/%3a/i.test(tail)) return ref
  return parts.slice(0, 10).join(':') + ':'
}

export const api = {
  health: () => request<HealthInfo>('GET', '/api/v1/health'),
  tvStartTiles: () => request<{ v: number; tiles: TvStartTile[]; max?: number }>('GET', '/api/v1/tv/start-tiles'),
  photoAlbums: () => request<PhotoAlbumsAnswer>('GET', '/api/v1/tv/photo-albums'),
  whoami: () => request<WhoAmI>('GET', '/api/v1/whoami'),
  // NetcastHub: the Netcast plugin's sources, played on the box.
  netcast: {
    sources: () => request<NetcastHubSources>('GET', '/api/v1/netcast/sources'),
    sourceSettings: () => request<IptvSourceSettings>('GET', '/api/v1/netcast/source-settings'),
    // The sources in the order they should have, each with its own switches.
    saveSourceSettings: (sources: IptvSourceSetting[]) => request<void>('PUT', '/api/v1/netcast/source-settings', { sources }),
    read: (id: string) => request<IptvList & { fetched?: boolean }>('POST', '/api/v1/netcast/read', { id }),
    play: (token: string, id: number, variant?: number) =>
      request<{ played: string; warning?: 'vavoo_proxy' }>('POST', '/api/v1/netcast/play', variant === undefined ? { token, id } : { token, id, variant }),
    guide: (token: string, ids: number[]) =>
      request<{ programmes: Record<string, NetcastNowNext>; loading: boolean; sources: number }>('POST', '/api/v1/netcast/guide', { token, ids }),
    // The detail panel: a channel's whole window of programmes and which guide
    // file it came from, a search over the loaded files, the match by hand
    // (an empty channel forgets it) and loading the files again.
    channelGuide: (token: string, id: number) => request<IptvChannelGuide>('POST', '/api/v1/netcast/guide/channel', { token, id }),
    searchGuide: (token: string, id: number, query: string) =>
      request<{ candidates: IptvGuideCandidate[]; loading: boolean }>('POST', '/api/v1/netcast/guide/search', { token, id, query }),
    matchGuide: (token: string, id: number, source: string, channel: string) =>
      request<void>('POST', '/api/v1/netcast/guide/match', { token, id, source, channel }),
    refreshGuide: () => request<{ loading: boolean; sources: number }>('POST', '/api/v1/netcast/guide/refresh'),
    // The channel sheet: the sources that have the same channel, telling one
    // apart from the others (and back), and testing or playing one source's stream.
    channelSources: (provider: string, channel: string) => request<IptvChannelSources>('POST', '/api/v1/netcast/channel/sources', { provider, channel }),
    splitChannel: (provider: string, channel: string, split: boolean) => request<{ split: boolean }>('POST', '/api/v1/netcast/channel/split', { provider, channel, split }),
    testStream: (provider: string, channel: string, variant = 0) =>
      request<{ result: string; status?: number }>('POST', '/api/v1/netcast/channel/test', { provider, channel, variant }),
    // Watch here: whether the stream plays in the browser as it is, and where from.
    watchStream: (provider: string, channel: string, variant = 0) =>
      request<IptvWatchResult>('POST', '/api/v1/netcast/channel/watch', { provider, channel, variant }),
    playStream: (provider: string, channel: string, variant = 0) =>
      request<{ played: string; warning?: 'vavoo_proxy' }>('POST', '/api/v1/netcast/channel/play', { provider, channel, variant }),
    // The source and channel a bouquet entry plays (the channel list opens the sheet with it).
    findChannel: (ref: string) => request<{ provider: string; providerName: string; channel: string; name: string }>('POST', '/api/v1/netcast/channel/find', { ref }),
    // The bouquets of the box that hold a channel, and the plan of one entry's
    // name or stream ("Use this one"); nothing changes before the plan is applied.
    channelBouquets: (provider: string, channel: string) => request<{ bouquets: IptvChannelBouquet[] }>('POST', '/api/v1/netcast/channel/bouquets', { provider, channel }),
    planChannelEntry: (body: { bouquet: string; ref: string; name?: string; use?: { provider: string; channel: string; variant?: number } }) =>
      request<{ plan: Plan }>('POST', '/api/v1/netcast/channel/entry/plan', body),
    // "Let the assistant look": the findings for a selection, and the plan
    // that saves what a person ticked. Looking changes nothing.
    // Guide ✓ / ✗ for up to 200 channels (reads only).
    guideState: (items: { provider: string; channel: string }[]) => request<IptvGuideState>('POST', '/api/v1/netcast/guide/state', { items }),
    lookAt: (items: { provider: string; channel: string }[]) => request<IptvLook>('POST', '/api/v1/netcast/review', { items }),
    planLook: (body: { twins: { provider: string; channel: string; service: string }[]; picons: { provider: string; channel: string; path: string }[] }) =>
      request<{ plan: Plan }>('POST', '/api/v1/netcast/review/plan', body),
    logo: (token: string, id: number) => requestBlob(`/api/v1/netcast/logo?token=${encodeURIComponent(token)}&id=${id}`),
    marks: () => request<{ marks: NetcastMark[] }>('GET', '/api/v1/netcast/marks'),
    favourite: (source: string, channel: string, favourite: boolean) =>
      request<void>('POST', '/api/v1/netcast/marks', { source, channel, favourite }),
    // The profile's favourites, folders, last played and hidden channels.
    library: () => request<IptvLibrary>('GET', '/api/v1/netcast/library'),
    star: (provider: string, channel: string, name: string, on: boolean, folderId = 0) =>
      request<void>('POST', '/api/v1/netcast/library/favourite', { provider, channel, name, on, folderId }),
    moveToFolder: (provider: string, channel: string, folderId: number) =>
      request<void>('POST', '/api/v1/netcast/library/move', { provider, channel, folderId }),
    rekey: (provider: string, name: string, channel: string) => request<void>('POST', '/api/v1/netcast/library/rekey', { provider, name, channel }),
    createFolder: (name: string) => request<IptvFolder>('POST', '/api/v1/netcast/library/folders', { name }),
    renameFolder: (id: number, name: string) => request<void>('PUT', `/api/v1/netcast/library/folders/${id}`, { name }),
    // A folder's channels as a list of their own (for the bouquet and the folder's guide grid).
    folderList: (id: number) => request<IptvFolderList>('POST', `/api/v1/netcast/library/folders/${id}/list`),
    // Chosen channels, or a whole source (or one of its groups), as a list a bouquet is made from.
    pickList: (body: { name?: string; items?: { provider: string; channel: string; name: string }[]; provider?: string; group?: string }) =>
      request<IptvFolderList>('POST', '/api/v1/netcast/library/pick/list', body),
    // The bouquet a folder was made into: in line with the folder or not, bring it in line, forget the link.
    folderBouquet: (id: number) => request<IptvFolderLink>('GET', `/api/v1/netcast/library/folders/${id}/bouquet`),
    compareFolderBouquet: (id: number) => request<IptvCompare>('POST', `/api/v1/netcast/library/folders/${id}/bouquet/compare`),
    forgetFolderBouquet: (id: number) => request<void>('DELETE', `/api/v1/netcast/library/folders/${id}/bouquet`),
    // The same for a bouquet made from a whole source or one of its groups.
    sourceBouquet: (provider: string, group = '') => request<IptvFolderLink>('GET', `/api/v1/netcast/library/source-link?provider=${encodeURIComponent(provider)}&group=${encodeURIComponent(group)}`),
    compareSourceBouquet: (provider: string, group = '') => request<IptvCompare>('POST', '/api/v1/netcast/library/source-link/compare', { provider, group }),
    forgetSourceBouquet: (provider: string, group = '') =>
      request<void>('DELETE', `/api/v1/netcast/library/source-link?provider=${encodeURIComponent(provider)}&group=${encodeURIComponent(group)}`),
    // The songs the radio stations among these channels play now (those that name one).
    radioTitles: (token: string, ids: number[]) => request<{ titles: { id: number; title: string }[] }>('POST', '/api/v1/netcast/radio/titles', { token, ids }),
    // The channels that several sources have, as groups of the same channel.
    sameChannels: () => request<{ groups: { provider: string; channel: string }[][] }>('GET', '/api/v1/netcast/channels/same'),
    orderChannels: (id: number, channels: { provider: string; channel: string }[]) =>
      request<void>('POST', `/api/v1/netcast/library/folders/${id}/order`, { channels }),
    deleteFolder: (id: number) => request<void>('DELETE', `/api/v1/netcast/library/folders/${id}`),
    orderFolders: (ids: number[]) => request<void>('POST', '/api/v1/netcast/library/folders/order', { ids }),
    hide: (kind: 'channel' | 'group', provider: string, key: string, name: string, hidden: boolean) =>
      request<void>('POST', '/api/v1/netcast/library/hide', { kind, provider, key, name, hidden }),
  },
  channels: {
    bouquets: () => request<{ bouquets: ChannelBouquet[]; editor: boolean }>('GET', '/api/v1/channels/bouquets'),
    bouquet: (ref: string) => request<{ entries: BouquetEntry[]; revision?: string }>('GET', `/api/v1/channels/bouquet?ref=${encodeURIComponent(ref)}`),
    // streams: also the internet channels of the bouquets (the channel list's "IPTV" filter).
    all: (refresh = false, streams = false) =>
      request<{ channels: ChannelInfo[]; refreshedAt: number; since: number; satellites?: ChannelSatellite[] }>('GET', `/api/v1/channels/all${refresh || streams ? `?${[refresh && 'refresh=1', streams && 'streams=1'].filter(Boolean).join('&')}` : ''}`),
    check: () => request<{ issues: ChannelIssue[] }>('GET', '/api/v1/channels/check'),
    // What the lists can show of the box's files: the pay mark, the lock, parental control set up or not.
    access: () => request<ChannelAccess>('GET', '/api/v1/channels/access'),
    // Lock or unlock channels; the box's PIN goes into this one call and is not kept.
    planLock: (refs: string[], lock: boolean, pin: string) => request<{ plan: Plan }>('POST', '/api/v1/channels/lock/plan', { refs, lock, pin }),
    vavooProxy: () => request<VavooProxyStatus>('GET', '/api/v1/channels/vavoo-proxy'),
    startVavooProxy: () => request<VavooProxyStatus>('POST', '/api/v1/channels/vavoo-proxy/start'),
    picons: () => request<{ sets: PiconSet[]; total: number; chosen: string }>('GET', '/api/v1/channels/picons'),
    choosePicons: (set: string) => request<{ chosen: string }>('PUT', '/api/v1/channels/picons', { set }),
    picon: (ref: string, name: string) => requestBlob(`/api/v1/channels/picon?ref=${encodeURIComponent(displayRef(ref))}&name=${encodeURIComponent(name)}`),
    // A logo chosen by hand for one channel (DreamHub's own choice; the TV is untouched).
    logoSets: (ref: string, name: string) =>
      request<LogoSetsAnswer>('GET', `/api/v1/channels/logo/sets?ref=${encodeURIComponent(ref)}&name=${encodeURIComponent(name)}`),
    piconInSet: (ref: string, name: string, set: string) =>
      requestBlob(`/api/v1/channels/picon?ref=${encodeURIComponent(ref)}&name=${encodeURIComponent(name)}&set=${encodeURIComponent(set)}`),
    customLogos: () => request<{ keys: string[] }>('GET', '/api/v1/channels/logo/custom'),
    chooseLogo: (ref: string, name: string, set: string) => request<LogoSaved>('PUT', '/api/v1/channels/logo', { ref, name, set }),
    uploadLogo: (ref: string, file: Blob) => request<LogoSaved>('POST', `/api/v1/channels/logo/upload?ref=${encodeURIComponent(ref)}`, file),
    searchLogos: (name: string) => request<{ results: LogoResult[] }>('GET', `/api/v1/channels/logo/search?name=${encodeURIComponent(name)}`),
    logoPreview: (path: string) => requestBlob(`/api/v1/channels/logo/preview?path=${encodeURIComponent(path)}`),
    fetchLogo: (ref: string, path: string) => request<LogoSaved>('POST', '/api/v1/channels/logo/online', { ref, path }),
    logoActive: () => request<LogoActive>('GET', '/api/v1/channels/logo/active'),
    reapplyLogos: () => request<{ written: number }>('POST', '/api/v1/channels/logo/reapply'),
    resetLogo: (ref: string) => request<void>('DELETE', `/api/v1/channels/logo?ref=${encodeURIComponent(ref)}`),
    // How the bouquet should look when done; the plan says what changes.
    // base: the revision the draft started from; the plan is refused when the bouquet changed since.
    planBouquet: (ref: string, kind: 'tv' | 'radio', entries: DraftEntry[], base?: string) =>
      request<{ plan: Plan }>('POST', '/api/v1/channels/bouquet/plan', { ref, kind, entries, ...(base ? { base } : {}) }),
    // The same over several bouquets (move and copy between them): one plan, one backup.
    planBouquetDrafts: (bouquets: BouquetDraftBody[]) =>
      request<{ plan: Plan }>('POST', '/api/v1/channels/bouquets/draft/plan', { bouquets }),
    planBouquets: (action: 'create' | 'rename' | 'delete', kind: 'tv' | 'radio', ref: string, name: string) =>
      request<{ plan: Plan }>('POST', '/api/v1/channels/bouquets/plan', { action, kind, ref, name }),
    planSync: (from: string, bouquets: string[] = []) =>
      request<ChannelSyncResult>('POST', '/api/v1/channels/sync/plan', { from, bouquets }),
    // Internet channels from an M3U list (N1): read it, then plan putting
    // chosen channels into a bouquet. Stream addresses never come back.
    readIptv: (url: string) => request<IptvList>('POST', '/api/v1/channels/iptv/read', { url }),
    uploadIptv: (file: Blob, name: string) => request<IptvList>('POST', `/api/v1/channels/iptv/upload?name=${encodeURIComponent(name)}`, file),
    planIptv: (target: { token: string; ids: number[]; remember?: boolean; twins?: { id: number; service: string }[]; logos?: boolean } & ({ bouquet: string } | { newName: string; kind: 'tv' | 'radio' })) =>
      request<IptvPlanResult>('POST', '/api/v1/channels/iptv/plan', target),
    // A guide for internet channels: the box's channel whose programme a channel shows.
    suggestIptvTwins: (token: string, ids: number[]) =>
      request<{ suggestions: IptvTwinSuggestion[] }>('POST', '/api/v1/channels/iptv/twins', { token, ids }),
    searchIptvTwins: (q: string) => request<{ results: IptvTwinHit[] }>('GET', `/api/v1/channels/iptv/twins/search?q=${encodeURIComponent(q)}`),
    // Editing an entry (B2): what it is, a guide proposed from its name, one plan for one entry or many.
    entryInfo: (entries: { bouquet: string; ref: string }[]) => request<{ entries: EntryInfo[] }>('POST', '/api/v1/channels/entries/info', { entries }),
    entryGuideProposals: (entries: { bouquet: string; ref: string }[]) =>
      request<{ proposals: EntryGuideProposal[] }>('POST', '/api/v1/channels/entries/guide-proposals', { entries }),
    // Export and import of one bouquet (B4); tidying up (B5). The export and the finders change nothing.
    exportBouquet: (bouquet: string, format: TransferFormat, full = false) =>
      request<BouquetExport>('POST', '/api/v1/channels/bouquets/export', { bouquet, format, full }),
    planImport: (file: Blob, target: { bouquet?: string; newName?: string; kind?: 'tv' | 'radio'; headings?: boolean }) => {
      const q = new URLSearchParams()
      if (target.bouquet) q.set('bouquet', target.bouquet)
      if (target.newName) q.set('newName', target.newName)
      if (target.kind) q.set('kind', target.kind)
      if (target.headings) q.set('headings', '1')
      return request<ImportPlan>('POST', `/api/v1/channels/bouquets/import/plan?${q.toString()}`, file)
    },
    tidyDuplicates: (bouquets: string[] = []) => request<{ groups: TidyGroup[]; scanned: number }>('POST', '/api/v1/channels/tidy/duplicates', { bouquets }),
    planEntries: (edits: EntryEdit[], everywhere = false) => request<{ plan: Plan }>('POST', '/api/v1/channels/entries/plan', { edits, everywhere }),
    // Lists DreamHub remembers, compared with their bouquets again on request.
    iptvSources: () => request<{ sources: IptvSource[] }>('GET', '/api/v1/channels/iptv/sources'),
    compareIptv: (id: number) => request<IptvCompare>('POST', `/api/v1/channels/iptv/sources/${id}/compare`),
    planIptvCompare: (id: number, token: string, ids: number[], logos = false, order = false) =>
      request<{ plan: Plan; logos?: { count: number; hosts: string[] } }>('POST', `/api/v1/channels/iptv/sources/${id}/plan`, order ? { token, ids, logos, order } : { token, ids, logos }),
    // Opens the chosen streams for a moment and says which answer.
    testIptv: (token: string, ids: number[]) =>
      request<{ results: { id: number; result: IptvProbe; status?: number }[] }>('POST', '/api/v1/channels/iptv/test', { token, ids }),
    netcastSources: () => request<NetcastSources>('GET', '/api/v1/channels/netcast/sources'),
    readNetcastList: (id: string) => request<IptvList>('POST', '/api/v1/channels/netcast/read', { id }),
    planNetcast: (body: NetcastPlanBody) => request<{ plan: Plan; file: string }>('POST', '/api/v1/channels/netcast/plan', body),
    guideSources: () => request<{ sources: GuideSource[] }>('GET', '/api/v1/channels/iptv/guide-sources'),
    listGithub: (url: string) => request<RepoListing>('POST', '/api/v1/channels/iptv/github', { url }),
    guideCoverage: (token: string, ids: number[], url: string) =>
      request<GuideCoverage>('POST', '/api/v1/channels/iptv/guide-coverage', { token, ids, url }),
    // Providers: where internet channels come from (admin only).
    iptvProviders: () => request<{ providers: IptvProvider[] }>('GET', '/api/v1/channels/iptv/providers'),
    addIptvProvider: (
      body: { kind: 'playlist'; name: string; url: string } | { kind: 'xtream'; name: string; host: string; username: string; password: string; xmltv?: boolean },
    ) => request<IptvProvider>('POST', '/api/v1/channels/iptv/providers', body),
    // A list given as a file, kept as a source of its own (replaced by the same call on the source).
    addIptvFileProvider: (file: Blob, name: string) => request<IptvProvider>('POST', `/api/v1/channels/iptv/providers/file?name=${encodeURIComponent(name)}`, file),
    addIptvStream: (body: IptvStreamBody) => request<IptvStreamResult>('POST', '/api/v1/channels/iptv/streams', body),
    replaceIptvFile: (id: number, file: Blob) => request<IptvProvider>('PUT', `/api/v1/channels/iptv/providers/${id}/file`, file),
    editIptvProvider: (id: number, body: { name?: string; url?: string; host?: string; username?: string; password?: string; xmltv?: boolean }) => request<IptvProvider>('PUT', `/api/v1/channels/iptv/providers/${id}`, body),
    removeIptvProvider: (id: number) => request<void>('DELETE', `/api/v1/channels/iptv/providers/${id}`),
    checkIptvProvider: (id: number) => request<{ ok: boolean; channels: number }>('POST', `/api/v1/channels/iptv/providers/${id}/check`),
    forgetIptv: (id: number) => request<void>('DELETE', `/api/v1/channels/iptv/sources/${id}`),
    backups: () => request<{ backups: ChannelBackup[]; dir?: string }>('GET', '/api/v1/channels/backups'),
    // B6: one bouquet as the box has it, a line per entry; B11: satellites.xml, read only.
    satellites: () =>
      request<{ satellites: SatelliteRow[]; source: string; found: boolean; custom?: boolean; canUpdate?: boolean }>('GET', '/api/v1/channels/satellites'),
    satelliteTransponders: (key: string) =>
      request<{ key: string; name: string; transponders: Transponder[] }>('GET', `/api/v1/channels/satellites/${encodeURIComponent(key)}/transponders`),
    planRestore: (filename: string) => request<{ plan: Plan }>('POST', '/api/v1/channels/backups/restore/plan', { filename }),
  },
  profiles: {
    list: () => request<ProfileList>('GET', '/api/v1/profiles'),
    startSession: (id: number, pin?: string) =>
      request<{ token: string; profile: Profile }>('POST', `/api/v1/profiles/${id}/session`, pin ? { pin } : undefined),
    endSession: () => request<void>('DELETE', '/api/v1/profiles/session'),
    create: (input: ProfileInput) => request<Profile>('POST', '/api/v1/profiles', input),
    update: (id: number, input: ProfileInput) => request<Profile>('PATCH', `/api/v1/profiles/${id}`, input),
    remove: (id: number) => request<void>('DELETE', `/api/v1/profiles/${id}`),
    // session: the household's single profile got its first PIN on a device
    // without a session — this device's session from now on.
    setMyPin: (pin: string, currentPin = '') => request<Profile & { session?: string }>('PUT', '/api/v1/profiles/me/pin', { pin, currentPin }),
    // The simple view, for the profile itself (an admin sets another's with update).
    setMySimple: (simple: boolean) => request<Profile>('PUT', '/api/v1/profiles/me/simple', { simple }),
  },
  // The phone's side of pairing with a TV (docs/PLAN_TV_HOME_SHORTCUTS.md, D8): public routes, the one-time code is the
  // credential. The TV's side (create a code, confirm) is the plugin's, not the web's.
  tvPair: {
    claim: (code: string, name?: string) =>
      request<{ id: string; secret: string; expiresIn: number }>('POST', '/api/v1/tv/pair/claim', name ? { code, name } : { code }),
    session: (id: string, secret: string, pin?: string) =>
      request<TvPairSession>('POST', `/api/v1/tv/pair/${encodeURIComponent(id)}/session`, pin ? { secret, pin } : { secret }),
  },
  favourites: {
    list: () => request<{ favourites: Favourite[] }>('GET', '/api/v1/favourites'),
    set: (kind: FavouriteKind, key: string, title: string, favourite: boolean) =>
      request<void>('PUT', '/api/v1/favourites', { kind, key, title, favourite }),
  },
  boxes: {
    list: () => request<{ boxes: BoxInfo[]; default: string }>('GET', '/api/v1/boxes'),
    overview: () => request<{ boxes: BoxStatus[] }>('GET', '/api/v1/boxes/overview'),
    test: (input: BoxInput) => request<{ deviceName: string; tuners: number }>('POST', '/api/v1/boxes/test', input),
    detect: (input: BoxInput) => request<BoxDetected>('POST', '/api/v1/boxes/detect', input),
    add: (input: BoxInput) => request<BoxInfo>('POST', '/api/v1/boxes', input),
    update: (id: string, input: BoxInput) => request<BoxInfo>('PATCH', `/api/v1/boxes/${encodeURIComponent(id)}`, input),
    planRemove: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/boxes/${encodeURIComponent(id)}/remove/plan`),
    pair: (id: string, input: { code: string; url?: string }) =>
      request<BoxInfo>('POST', `/api/v1/boxes/${encodeURIComponent(id)}/pair`, input),
    unpair: (id: string) => request<BoxInfo>('DELETE', `/api/v1/boxes/${encodeURIComponent(id)}/pair`),
    wake: (id: string) => request<BoxWakeResult>('POST', `/api/v1/boxes/${encodeURIComponent(id)}/wake`),
  },
  // This box shows a code that the DreamHub of another box pairs with.
  peer: {
    code: () => request<PairingCode>('POST', '/api/v1/peer/code'),
  },
  deviceInfo: () => request<DeviceInfo>('GET', '/api/v1/deviceinfo'),
  // The user guide for the Help panel; a language without a guide gets English (the answer says which).
  help: (lang: string) => request<HelpGuide>('GET', `/api/v1/help?lang=${encodeURIComponent(lang)}`),
  // Reception of the tuner showing the current channel; signal null without numbers.
  tunerSignal: () => request<{ available: boolean; signal: TunerSignal | null }>('GET', '/api/v1/deviceinfo/signal'),
  // The receiver's own setup menus, read only (docs/BOXSETTINGS_PLAN.md, S1).
  boxSettings: {
    overview: (refresh = false) => request<BoxSettingsOverview>('GET', `/api/v1/boxsettings${refresh ? '?refresh=1' : ''}`),
    section: async (key: string) => {
      const r = await request<{ section: BoxSettingSection; items: BoxSetting[] | null }>('GET', `/api/v1/boxsettings/sections/${encodeURIComponent(key)}`)
      return { ...r, items: r.items ?? [] } // a menu with no settings (an older backend sent null)
    },
    everyday: () => request<{ available: boolean; groups: BoxSettingEverydayGroup[] }>('GET', '/api/v1/boxsettings/everyday'),
    compare: (from: string) => request<{ available: boolean; rows: BoxSettingCompareRow[]; same: number }>('GET', `/api/v1/boxsettings/everyday/compare?from=${encodeURIComponent(from)}`),
    // available: false (with a reason) when the box has no setup menus to search; a signal drops a request that is no longer wanted.
    search: (q: string, signal?: AbortSignal) => request<{ available: boolean; reason?: string; hits: BoxSettingHit[] }>('GET', `/api/v1/boxsettings/search?q=${encodeURIComponent(q)}`, undefined, signal),
    // A change is a plan (S3); a risky one also sends the profile's PIN, or confirmRisk for a profile without one.
    // Restart the box's GUI as a plan (S4): saves what enigma2 holds and applies restart-needing settings.
    restartGui: (confirmRecording = false) => request<{ plan: Plan }>('POST', '/api/v1/boxsettings/restart-gui', { confirmRecording }),
    plan: (changes: BoxSettingChangeRequest[], extra: { pin?: string; confirmRisk?: boolean } = {}) =>
      request<{ plan: Plan }>('POST', '/api/v1/boxsettings/plan', { changes, ...extra }),
  },
  navigation: () => request<Navigation>('GET', '/api/v1/navigation'),
  settings: {
    get: () => request<SettingsView>('GET', '/api/v1/settings'),
    // A null value resets that key to its default (backend/README.md).
    update: (values: Record<string, unknown>) =>
      request<SettingsView>('PATCH', '/api/v1/settings', { values }),
  },
  hubs: () => request<{ hubs: HubStatus[] }>('GET', '/api/v1/hubs'),
  connectors: () => request<{ connectors: ConnectorState[] }>('GET', '/api/v1/connectors'),
  timers: () => request<{ timers: Timer[]; tuners: number; tunerStates?: TunerState[] }>('GET', '/api/v1/timers'),
  // backend/internal/hubs.createRequest (internal/hubs/timer.go) — used
  // directly by TimerHub's own future UI and by DiscoveryHub's "create
  // timer from a recommendation" hand-off (CONCEPT.md: DiscoveryHub calls
  // TimerHub's API, not its Go code).
  timerPlan: (req: {
    serviceReference: string
    serviceName: string
    name: string
    description?: string
    begin: number
    end: number
    marginBefore?: number
    marginAfter?: number
    // The EPG event being recorded, when known (GuideHub) — the box links
    // the timer to it.
    eventId?: number
  }) => request<{ plan: Plan }>('POST', '/api/v1/timers/plan', req),
  // Identify the timer exactly as GET /api/v1/timers lists it.
  // Disable (enabled=false) or enable a timer: preview, then apply.
  timerTogglePlan: (t: { serviceReference: string; begin: number; end: number }, enabled: boolean) =>
    request<{ plan: Plan }>('POST', '/api/v1/timers/toggle/plan', { serviceReference: t.serviceReference, begin: t.begin, end: t.end, enabled }),
  // Edit a timer: preview Before → After, then apply. Only the changed fields are sent.
  timerChangePlan: (t: { serviceReference: string; begin: number; end: number }, change: TimerChange) =>
    request<{ plan: Plan }>('POST', '/api/v1/timers/change/plan', { serviceReference: t.serviceReference, begin: t.begin, end: t.end, change }),
  // The folders the box records into.
  timerLocations: () => request<{ locations: string[] }>('GET', '/api/v1/timers/locations'),
  timerDeletePlan: (t: { serviceReference: string; begin: number; end: number }) =>
    request<{ plan: Plan }>('POST', '/api/v1/timers/delete/plan', {
      serviceReference: t.serviceReference,
      begin: t.begin,
      end: t.end,
    }),
  // Every finished one-off timer, as one plan; no plan when there is none.
  timerCleanupPlan: () => request<{ plan?: Plan; count: number }>('POST', '/api/v1/timers/cleanup/plan', {}),
  autoTimers: () => request<AutoTimers>('GET', '/api/v1/timers/autotimers'),
  autoTimerSimulate: () => request<{ timers: SimulatedTimer[] }>('GET', '/api/v1/timers/autotimers/simulate'),
  plans: {
    // backend/internal/plan.Result.
    // `data` is what the plan produced for the client alone (a new webhook path, shown once).
    apply: (id: string) => request<{ planId: string; action: string; data?: Record<string, unknown> }>('POST', `/api/v1/plans/${encodeURIComponent(id)}/apply`),
  },
  media: {
    // Every finished recording in one list, newest first (the simple view); not available off the box.
    recent: (q = '', offset = 0, limit = 30) =>
      request<{ available: boolean; total: number; items: RecentRecording[] }>('GET', `/api/v1/media/recent?${new URLSearchParams({ q, offset: String(offset), limit: String(limit) })}`),
    // Recordings left part-way (read from the box's own cut lists); not available off the box.
    continue: () => request<{ available: boolean; items: ContinueItem[] }>('GET', '/api/v1/media/continue'),
    // Play a recording on the TV, from startSec if given.
    playOnTv: (path: string, title: string, startSec?: number) =>
      request<{ playing: string }>('POST', '/api/v1/media/play', { path, title, startSec }),
    // One folder; no dir means the box's first recording folder.
    // A recording's own cover art from the box's disk (not TMDB).
    cover: (path: string, kind: 'poster' | 'backdrop' = 'poster') =>
      requestBlob(`/api/v1/media/cover?path=${encodeURIComponent(path)}&kind=${kind}`),
    folder: (dir?: string) =>
      request<MediaFolder>('GET', `/api/v1/media/movies${dir ? `?dir=${encodeURIComponent(dir)}` : ''}`),
    suggestName: (path: string, source: SuggestionSource) =>
      request<{ suggestions: NameSuggestion[] }>('POST', '/api/v1/media/rename/suggest', { path, source }),
    // Many recordings at once, named by the naming scheme (Settings → Recordings).
    // names: the names chosen in the preview, by path (a candidate or typed).
    // ai: ask the AI about the rows still unclear (one call, counted against the
    // daily limit), and send back the answers already given, by path (R4).
    batchRenamePlan: (
      paths: string[],
      source: 'metadata' | 'tmdb',
      folders: boolean,
      names?: Record<string, string>,
      ai?: { ask: boolean; answers: Record<string, BatchAIAnswer> },
      plexScan?: boolean,
      jellyfinScan?: boolean,
    ) =>
      request<{ plan?: Plan; items: BatchRenameItem[]; folders?: string[]; plexScan?: BatchPlexScan; jellyfinScan?: BatchJellyfinScan }>('POST', '/api/v1/media/rename/batch/plan', {
        paths,
        source,
        folders,
        ...(names && Object.keys(names).length ? { names } : {}),
        ...(ai?.ask ? { ai: true } : {}),
        ...(ai && Object.keys(ai.answers).length ? { aiAnswers: ai.answers } : {}),
        ...(plexScan ? { plexScan: true } : {}),
        ...(jellyfinScan ? { jellyfinScan: true } : {}),
      }),
    // Undo of the latest batch rename, for a day (R3): which one, and its plan.
    undoBatch: () => request<{ batch: UndoBatch | null }>('GET', '/api/v1/media/rename/undo'),
    undoPlan: (id: number) => request<{ plan: Plan; items: UndoItem[]; folders: string[] }>('POST', '/api/v1/media/rename/undo/plan', { id }),
    // Correcting the series a title was matched to (R2): look it up by title,
    // remember the choice (id 0: no show there) or forget it. Changes no recording.
    searchShows: (title: string) => request<{ results: ShowHit[] }>('POST', '/api/v1/media/rename/shows', { title }),
    setShowMatch: (body: { title: string; source: 'tmdb' | 'tvmaze'; id?: number; name?: string; forget?: boolean }) =>
      request<{ ok: boolean }>('POST', '/api/v1/media/rename/shows/match', body),
    // The scheme editor's live preview (R7): the schemes as typed, over up to five
    // real recordings and made-up examples. Read-only, nothing is saved.
    namingPreview: (schemes: NamingSchemes) => request<NamingPreview>('POST', '/api/v1/media/naming/preview', schemes),
    // Covers from enrichment written next to recordings that have none.
    saveCoversPlan: (paths: string[]) => request<{ plan?: Plan; items: CoverItem[] }>('POST', '/api/v1/media/covers/plan', { paths }),
    // Kodi's .nfo files and artwork, for recordings already named by the scheme (R6).
    kodiPlan: (paths: string[]) =>
      request<{ plan?: Plan; items: KodiItem[]; shows: KodiShow[]; fanart: boolean }>('POST', '/api/v1/media/kodi/plan', { paths }),
    // title also changes the .ts.meta title the box's own list shows.
    renamePlan: (path: string, newName: string, title?: string) =>
      request<{ plan: Plan }>('POST', '/api/v1/media/rename/plan', { path, newName, title }),
    folders: () => request<MediaFolders>('GET', '/api/v1/media/folders'),
    folderCreatePlan: (parent: string, name: string) => request<{ plan: Plan; dir: string }>('POST', '/api/v1/media/folders/create/plan', { parent, name }),
    folderRenamePlan: (dir: string, newName: string) =>
      request<{ plan: Plan; dir: string; files: number; recordings: number }>('POST', '/api/v1/media/folders/rename/plan', { dir, newName }),
    // Deletes the folders and everything in them for good; `folders` is what the person confirms.
    folderDeletePlan: (dirs: string[]) => request<{ plan: Plan; folders: FolderContents[] }>('POST', '/api/v1/media/folders/delete/plan', { dirs }),
    // Moves every file of the recordings into dir (made on apply when new); no plan when nothing would move.
    movePlan: (paths: string[], dir: string) =>
      request<{ plan?: Plan; items: MoveItem[]; dir: string; folders?: string[] }>('POST', '/api/v1/media/move/plan', { paths, dir }),
    // What is inside one recording or video file (ffprobe on the box), for its details.
    info: (path: string) => request<{ path: string; size: number; info: MediaInfo; scheduled?: number; short?: boolean }>('GET', `/api/v1/media/info?path=${encodeURIComponent(path)}`),
    trashPlan: (paths: string[]) => request<{ plan: Plan }>('POST', '/api/v1/media/trash/plan', { paths }),
    trash: () => request<{ items: TrashItem[] }>('GET', '/api/v1/media/trash'),
    restorePlan: (paths: string[]) => request<{ plan: Plan }>('POST', '/api/v1/media/trash/restore/plan', { paths }),
    emptyPlan: (paths: string[]) => request<{ plan: Plan; bytes: number }>('POST', '/api/v1/media/trash/empty/plan', { paths }),
    disk: () => request<{ disks: Disk[] }>('GET', '/api/v1/media/disk'),
    // Ad detection: queue an analysis per recording (it changes nothing),
    // and read one recording's last result.
    adScanStart: (paths: string[]) =>
      request<{ items: { path: string; jobId?: number; existing?: boolean; reason?: string }[] }>('POST', '/api/v1/media/adscan', { paths }),
    // Cutting ticked breaks out of a recording: a preview; applying it
    // queues the cut (a "media.trim" job).
    trimPlan: (path: string, blocks: { start: number; end: number }[]) =>
      request<{ plan: Plan; keep: { start: number; end: number }[] }>('POST', '/api/v1/media/trim/plan', { path, blocks }),
    // Marking ticked breaks in the recording's own cut list, without
    // changing the recording itself — for jumping past them with the
    // box's own remote. Runs at once on apply, no background job.
    markPlan: (path: string, blocks: { start: number; end: number }[]) =>
      request<{ plan: Plan }>('POST', '/api/v1/media/adscan/mark/plan', { path, blocks }),
    adScanResult: (path: string) =>
      request<{ path: string; analyzedAt: string; result: AdScanResult }>('GET', `/api/v1/media/adscan?path=${encodeURIComponent(path)}`),
  },
  // The background queue; changes arrive live on the event stream.
  jobs: {
    list: () => request<{ jobs: Job[]; blockedBy: string }>('GET', '/api/v1/jobs'),
    cancel: (id: number) => request<Job>('POST', `/api/v1/jobs/${id}/cancel`),
  },
  guide: {
    bouquets: () => request<{ bouquets: Bouquet[] }>('GET', '/api/v1/guide/bouquets'),
    // service narrows the answer to one channel (the channel view).
    grid: (bouquet: string, start: number, end: number, service?: string) =>
      request<{ channels: ChannelSchedule[] }>(
        'GET',
        `/api/v1/guide/grid?bouquet=${encodeURIComponent(bouquet)}&start=${start}&end=${end}` +
          (service ? `&service=${encodeURIComponent(service)}` : ''),
      ),
    // Now and next on every channel of a bouquet, one call to the box.
    nowNext: (bouquet: string) => request<{ channels: NowNext[] }>('GET', `/api/v1/guide/nownext?bouquet=${encodeURIComponent(bouquet)}`),
    // Other airings of a programme, not over yet; available: false when the box has no such search.
    similar: (ref: string, event: number) =>
      request<{ available: boolean; events: EPGEvent[] }>('GET', `/api/v1/guide/similar?ref=${encodeURIComponent(ref)}&event=${event}`),
    // The channel's logo from the box (404 when it has none).
    picon: (ref: string, name: string) => requestBlob(`/api/v1/guide/picon?ref=${encodeURIComponent(displayRef(ref))}&name=${encodeURIComponent(name)}`),
  },
  radio: {
    // The radio bouquets, then all radio stations (`all`, unnamed).
    bouquets: () => request<{ bouquets: Bouquet[]; all: string }>('GET', '/api/v1/radio/bouquets'),
    // Every station of a radio bouquet with now/next (null without EPG),
    // and what the box is playing.
    stations: (bouquet: string) =>
      request<{ stations: NowNext[]; playing: string }>('GET', `/api/v1/radio/stations?bouquet=${encodeURIComponent(bouquet)}`),
    // The station's radio text (the "now playing" line its stream carries);
    // listens in for up to ~25 s, so it is asked for the station that plays.
    text: (ref: string) => request<{ ref: string; text: string }>('GET', `/api/v1/radio/text?ref=${encodeURIComponent(ref)}`),
    // Radio recordings that haven't ended yet, soonest first.
    timers: () => request<{ timers: Timer[] }>('GET', '/api/v1/radio/timers'),
    picon: (ref: string, name: string) => requestBlob(`/api/v1/radio/picon?ref=${encodeURIComponent(displayRef(ref))}&name=${encodeURIComponent(name)}`),
  },
  tls: () => request<TlsInfo>('GET', '/api/v1/tls'),
  stream: {
    // The TV bouquets (no headings).
    bouquets: () => request<{ bouquets: Bouquet[] }>('GET', '/api/v1/stream/bouquets'),
    // A bouquet's channels with now/next, and what the box shows.
    channels: (bouquet: string) =>
      request<{ channels: NowNext[]; playing: string }>('GET', `/api/v1/stream/channels?bouquet=${encodeURIComponent(bouquet)}`),
    picon: (ref: string, name: string) => requestBlob(`/api/v1/stream/picon?ref=${encodeURIComponent(displayRef(ref))}&name=${encodeURIComponent(name)}`),
    // The streams themselves are read by src/streaming/tsPlayer.ts.
    // Plays a recording of this box on another box's screen (M7); the hub
    // streams it from here.
    playOn: (target: string, path: string, title?: string) =>
      request<{ playing: string; target: string }>('POST', '/api/v1/stream/recording/play-on', { target, path, title }),
    // Feeds: the channels and guide of the boxes for other players (admin).
    // The key in a feed is the credential in its URLs; never log or show it
    // outside the sheet.
    feeds: {
      list: () => request<{ feeds: StreamFeed[] }>('GET', '/api/v1/stream/feeds'),
      create: (input: StreamFeedInput) => request<StreamFeed>('POST', '/api/v1/stream/feeds', input),
      change: (id: number, input: Partial<StreamFeedInput>) => request<StreamFeed>('PATCH', `/api/v1/stream/feeds/${id}`, input),
      remove: (id: number) => request<void>('DELETE', `/api/v1/stream/feeds/${id}`),
      status: (id: number) => request<StreamFeedStatus>('GET', `/api/v1/stream/feeds/${id}/status`),
      // The TV bouquets of one box (the sheet offers several boxes at once).
      bouquetsOf: (box: string) => request<{ bouquets: Bouquet[] }>('GET', `/api/v1/stream/bouquets?box=${encodeURIComponent(box)}`),
      // The box's radio bouquets, then all radio stations (`all`, unnamed).
      radioBouquetsOf: (box: string) => request<{ bouquets: Bouquet[]; all: string }>('GET', `/api/v1/radio/bouquets?box=${encodeURIComponent(box)}`),
    },
  },
  series: {
    markers: () => request<{ markers: SeriesMarker[] }>('GET', '/api/v1/series/markers'),
    detail: (id: number) => request<SeriesDetail>('GET', `/api/v1/series/markers/${id}`),
    // The series' own cover art from its folder on the box (folder.jpg).
    cover: (id: number) => requestBlob(`/api/v1/series/markers/${id}/cover`),
    upcoming: () => request<{ episodes: UpcomingEpisode[] }>('GET', '/api/v1/series/upcoming'),
  },
  discovery: {
    status: () => request<DiscoveryStatus>('GET', '/api/v1/discovery/status'),
    taste: () => request<TasteProfile>('GET', '/api/v1/discovery/taste'),
    // The last generated picks, without a new AI call.
    saved: () => request<{ saved: SavedPicks | null }>('GET', '/api/v1/discovery/recommendations'),
    generate: (bouquet: string, useTaste: boolean) =>
      request<DiscoveryStatus & { recommendations: Recommendation[]; taste: TasteCounts; bouquet: string; generatedAt: number }>(
        'POST',
        '/api/v1/discovery/recommendations',
        { bouquet, useTaste },
      ),
    // "Not for me": titles the user does not want proposed again (by series part).
    notForMe: () => request<{ notForMe: { title: string }[] }>('GET', '/api/v1/discovery/feedback'),
    hide: (title: string) => request<{ title: string }>('POST', '/api/v1/discovery/feedback', { title }),
    unhide: (title: string) => request<void>('DELETE', `/api/v1/discovery/feedback?title=${encodeURIComponent(title)}`),
    // Followed or recorded series with a coming broadcast; no AI involved.
    continueSeries: (bouquet: string) =>
      request<{ items: SeriesToContinue[] }>('GET', `/api/v1/discovery/continue?bouquet=${encodeURIComponent(bouquet)}`),
  },
  push: {
    // A test notification with the saved settings.
    test: () => request<{ sent: boolean }>('POST', '/api/v1/push/test'),
  },
  enrich: {
    // Read-only despite the POST (a batch of titles).
    lookup: (items: EnrichQuery[]) =>
      request<{ enabled: boolean; results: (EnrichInfo | null)[] }>('POST', '/api/v1/enrich/lookup', { items }),
    // Served by DreamHub from its own cache; the browser never contacts TMDB.
    image: (size: string, path: string) => requestBlob(`/api/v1/enrich/image/${size}${path}`),
    // Ratings (OMDb) and a logo (fanart.tv) for one title's detail view.
    extras: (kind: 'movie' | 'tv', id: number) =>
      request<{ extras: EnrichExtras | null }>('GET', `/api/v1/enrich/extras?kind=${kind}&id=${id}`),
    logo: (path: string) => requestBlob(`/api/v1/enrich/logo?path=${encodeURIComponent(path)}`),
  },
  dashboard: {
    get: () => request<DashboardLayout>('GET', '/api/v1/dashboard'),
    save: (layout: DashboardLayout) => request<DashboardLayout>('PUT', '/api/v1/dashboard', layout),
    reset: () => request<DashboardLayout>('DELETE', '/api/v1/dashboard'),
    // The viewers' start page, designed by an admin.
    template: () => request<DashboardLayout>('GET', '/api/v1/dashboard/template'),
    saveTemplate: (layout: DashboardLayout) => request<DashboardLayout>('PUT', '/api/v1/dashboard/template', layout),
    sources: () => request<{ sources: ViewSource[] }>('GET', '/api/v1/dashboard/sources'),
    // Read-only despite the POST (structured criteria, not a query string).
    view: (source: string, query: ViewQuery, timeZone: string) =>
      request<ViewResult>('POST', '/api/v1/dashboard/view', { source, query, timeZone }),
  },
  // limit: results per hub (the palette takes the default of five).
  // fast: a short time limit per hub — the hubs that missed it come back in
  // `late`, to be asked again with `hubs`.
  search: (query: string, limit?: number, opt?: { fast?: boolean; hubs?: string[] }) =>
    request<{ results: SearchResult[]; late?: string[] }>(
      'GET',
      `/api/v1/search?q=${encodeURIComponent(query)}${limit ? `&limit=${limit}` : ''}${opt?.fast ? '&fast=1' : ''}${opt?.hubs?.length ? `&hubs=${opt.hubs.map(encodeURIComponent).join(',')}` : ''}`,
    ),
  capabilities: {
    list: () => request<{ capabilities: CapabilityInfo[] }>('GET', '/api/v1/capabilities'),
  },
  tokens: {
    list: () => request<{ tokens: ApiToken[] }>('GET', '/api/v1/tokens'),
    // kind defaults to "api"; allowed (mcp/agent only) defaults to every
    // read and plan capability that is not sensitive.
    create: (name: string, kind: ApiTokenKind = 'api', allowed?: string[]) =>
      request<CreatedApiToken>('POST', '/api/v1/tokens', { name, kind, ...(allowed ? { allowed } : {}) }),
    setAllowed: (id: number, allowed: string[]) => request<ApiToken>('PATCH', `/api/v1/tokens/${id}`, { allowed }),
    setNotifyProposals: (id: number, notifyProposals: boolean) => request<ApiToken>('PATCH', `/api/v1/tokens/${id}`, { notifyProposals }),
    revoke: (id: number) => request<void>('DELETE', `/api/v1/tokens/${id}`),
  },
  // The AI settings (settings.global): provider state with today's token use,
  // and "Test connection" against the saved settings (always a 200 + a code).
  ai: {
    status: () => request<AiStatus>('GET', '/api/v1/ai/status'),
    test: () => request<AiTestResult>('POST', '/api/v1/ai/test', {}),
  },
  // The built-in assistant (assistant.use). ask holds the request up to 60 s.
  // History is only what this browser tab holds; the box stores none of it.
  assistant: {
    status: () => request<AssistantStatus>('GET', '/api/v1/assistant/status'),
    ask: (question: string, history: AskTurn[], language: string) =>
      request<AskAnswer>('POST', '/api/v1/assistant/ask', { question, history, language }),
  },
  // What assistants proposed. Opening makes a fresh plan (a POST); a recordings
  // proposal asks for the profile's PIN.
  proposals: {
    list: () => request<{ proposals: Proposal[] }>('GET', '/api/v1/proposals'),
    open: (id: number, pin?: string) => request<ProposalReview>('POST', `/api/v1/proposals/${id}/open`, pin ? { pin } : undefined),
    discard: (id: number) => request<void>('DELETE', `/api/v1/proposals/${id}`),
    // Creates the rule of a rule proposal (the person's confirmation).
    confirmRule: (id: number) => request<{ rule: StoredRule }>('POST', `/api/v1/proposals/${id}/confirm-rule`),
  },
  // AutomationHub's rules (needs automation.manage). A rule document is the
  // JSON of RULES_PLAN.md; the server validates it and answers invalid_rule
  // with details.issues. Changing a rule never applies anything.
  rules: {
    catalog: () => request<{ capabilities: RuleCapability[] }>('GET', '/api/v1/rules/catalog'),
    list: () => request<{ rules: StoredRule[] }>('GET', '/api/v1/rules'),
    get: (id: number) => request<{ rule: StoredRule }>('GET', `/api/v1/rules/${id}`),
    create: (rule: RuleDoc) => request<{ rule: StoredRule }>('POST', '/api/v1/rules', rule),
    update: (id: number, rule: RuleDoc) => request<{ rule: StoredRule }>('PUT', `/api/v1/rules/${id}`, rule),
    remove: (id: number) => request<void>('DELETE', `/api/v1/rules/${id}`),
    setStage: (id: number, stage: 'notify' | 'propose') => request<{ rule: StoredRule }>('POST', `/api/v1/rules/${id}/stage`, { stage }),
    setEnabled: (id: number, enabled: boolean) => request<{ rule: StoredRule }>('POST', `/api/v1/rules/${id}/enabled`, { enabled }),
    // The run stage: show what would be confirmed, then confirm exactly that
    // (the hash) with the profile's PIN when it has one.
    envelope: (id: number) => request<RuleEnvelope>('GET', `/api/v1/rules/${id}/envelope`),
    confirmRun: (id: number, hash: string, pin?: string) => request<{ rule: StoredRule }>('POST', `/api/v1/rules/${id}/confirm-run`, { hash, pin }),
    runs: (id: number) => request<{ runs: RuleRunInfo[] }>('GET', `/api/v1/rules/${id}/runs`),
    dryRun: (id: number) => request<RuleDryRun>('POST', `/api/v1/rules/${id}/dry-run`),
    dryRunDraft: (rule: RuleDoc) => request<RuleDryRun>('POST', '/api/v1/rules/dry-run', rule),
  },
  // user: a profile's id, 0 for the system's own entries, -1 everyone's.
  changes: (limit = 20, user = -1) =>
    request<{ changes: ChangeEntry[] }>('GET', `/api/v1/changes?limit=${limit}${user >= 0 ? `&user=${user}` : ''}`),
  system: {
    // items picks exactly those items of a section (?items.<section>=…);
    // without it a section brings its default-included items.
    backup: (sections?: string[], items?: Record<string, string[]>) => {
      const params = new URLSearchParams()
      if (sections?.length) params.set('sections', sections.join(','))
      for (const [section, ids] of Object.entries(items ?? {})) params.set('items.' + section, ids.join(','))
      const q = params.toString()
      return request<BackupFile>('GET', `/api/v1/system/backup${q ? `?${q}` : ''}`)
    },
    // The same backup sealed with a password (docs/archive/PLAN_TAKEOVER.md, T2).
    // The password goes in the body only, never into the address. secrets
    // and ca also seal the secrets part (secret settings, password hashes,
    // profiles with PIN hashes, IPTV logins) and the certificate authority
    // (T3); only for a signed-in profile, never for a token.
    backupEncrypted: (
      password: string,
      sections?: string[],
      items?: Record<string, string[]>,
      include?: BackupSecretsChoice,
    ) => {
      const params = new URLSearchParams()
      if (sections?.length) params.set('sections', sections.join(','))
      for (const [section, ids] of Object.entries(items ?? {})) params.set('items.' + section, ids.join(','))
      const q = params.toString()
      return request<SealedBackupFile>('POST', `/api/v1/system/backup${q ? `?${q}` : ''}`, { password, ...include })
    },
    backupSections: () => request<BackupSectionsList>('GET', '/api/v1/system/backup/sections'),
    // replaceInstallation: this installation replaces the one the file came
    // from and takes its identity (push topic, Plex client id); otherwise
    // they are kept and the plan's warnings say so (docs/archive/PLAN_TAKEOVER.md).
    // password opens a sealed file (backup_password_required without it,
    // backup_password_wrong when it does not open it); it travels beside the
    // file's own fields in the body.
    restorePlan: (file: BackupFile | SealedBackupFile, opts?: { replaceInstallation?: boolean; password?: string }) =>
      request<{ plan: Plan }>(
        'POST',
        `/api/v1/system/backup/restore${opts?.replaceInstallation ? '?replaceInstallation=true' : ''}`,
        opts?.password ? { ...file, password: opts.password } : file,
      ),
    // App15: backups kept on the box. save takes the same sections as backup.
    // With a password the stored file is sealed, and may carry the secrets
    // part and the CA as backupEncrypted does.
    saveBackup: (
      sections?: string[],
      items?: Record<string, string[]>,
      password?: string,
      include?: BackupSecretsChoice,
    ) => {
      const params = new URLSearchParams()
      if (sections?.length) params.set('sections', sections.join(','))
      for (const [section, ids] of Object.entries(items ?? {})) params.set('items.' + section, ids.join(','))
      const q = params.toString()
      return request<{ file: StoredBackup }>(
        'POST',
        `/api/v1/system/backup/save${q ? `?${q}` : ''}`,
        password ? { password, ...include } : undefined,
      )
    },
    storedBackups: () => request<{ dir: string; files: StoredBackup[] }>('GET', '/api/v1/system/backup/files'),
    storedBackup: (name: string) =>
      request<BackupFile | SealedBackupFile>('GET', `/api/v1/system/backup/files/${encodeURIComponent(name)}`),
    restoreStoredPlan: (name: string, opts?: { replaceInstallation?: boolean; password?: string }) =>
      request<{ plan: Plan }>(
        'POST',
        `/api/v1/system/backup/files/${encodeURIComponent(name)}/restore${opts?.replaceInstallation ? '?replaceInstallation=true' : ''}`,
        opts?.password ? { password: opts.password } : undefined,
      ),
    deleteStoredBackup: (name: string) => request<void>('DELETE', `/api/v1/system/backup/files/${encodeURIComponent(name)}`),
    // "Take over from the box" (docs/archive/PLAN_TAKEOVER.md, T6). The taking end:
    // ask a paired box for its backup (its administrator confirms there),
    // then ask for the restore plan until the box has confirmed — a pending
    // answer while it has not — and cancel. The password travels in the body
    // only, sealed by the backend before it goes on to the box.
    takeoverStart: (box: string, password: string, include: BackupSecretsChoice) =>
      request<TakeoverTicket>('POST', '/api/v1/system/takeover', { box, password: password || undefined, ...include }),
    takeoverRestorePlan: (id: string, opts?: { replaceInstallation?: boolean; password?: string }) =>
      request<{ plan: Plan } | TakeoverPending>(
        'POST',
        `/api/v1/system/takeover/${encodeURIComponent(id)}/restore${opts?.replaceInstallation ? '?replaceInstallation=true' : ''}`,
        opts?.password ? { password: opts.password } : undefined,
      ),
    takeoverCancel: (id: string) => request<void>('DELETE', `/api/v1/system/takeover/${encodeURIComponent(id)}`),
    // The giving end: the request waiting on this box, its preview (what
    // would leave, by name) and declining it.
    takeoverIncoming: () => request<{ request: IncomingTakeover | null }>('GET', '/api/v1/system/takeover/incoming'),
    takeoverConfirmPlan: (id: string) =>
      request<{ plan: Plan }>('POST', `/api/v1/system/takeover/incoming/${encodeURIComponent(id)}/plan`),
    takeoverDecline: (id: string) => request<void>('DELETE', `/api/v1/system/takeover/incoming/${encodeURIComponent(id)}`),
    // The box self-test (admin only): the last report, a new run, and the
    // run's captured answers as a zip.
    selfTest: () => request<{ report: SelfTestReport | null }>('GET', '/api/v1/system/selftest'),
    runSelfTest: () => request<{ report: SelfTestReport }>('POST', '/api/v1/system/selftest'),
    selfTestZip: () => requestBlob('/api/v1/system/selftest/download'),
  },
  admin: {
    // DreamHub's own update: a newer version (check asks again now), and its
    // preview, applied through plans.apply.
    selfUpdate: (check = false) => request<SelfUpdateView>('GET', `/api/v1/admin/self-update${check ? '?check=1' : ''}`),
    selfUpdatePlan: () => request<{ plan: Plan; release: SelfUpdateRelease }>('POST', '/api/v1/admin/self-update/plan'),
    // The box's services (enigma2, DreamHub, Samba, …) and their state.
    services: () => request<{ services: ServiceUnit[] }>('GET', '/api/v1/admin/services'),
    // Preview restarting (or starting) one; applied through plans.apply.
    servicePlan: (name: string) => request<{ plan: Plan }>('POST', '/api/v1/admin/services/plan', { name }),
    logLevel: {
      get: () => request<LogLevel>('GET', '/api/v1/admin/log-level'),
      set: (level: 'info' | 'debug', minutes?: number) => request<LogLevel>('PUT', '/api/v1/admin/log-level', { level, minutes }),
    },
    logs: (filter: { unit?: string; level?: string; text?: string; limit?: number }) => {
      const params = new URLSearchParams()
      if (filter.unit) params.set('unit', filter.unit)
      if (filter.level) params.set('level', filter.level)
      if (filter.text) params.set('text', filter.text)
      params.set('limit', String(filter.limit ?? 200))
      return request<{ entries: LogEntry[] }>('GET', `/api/v1/admin/logs?${params}`)
    },
    // Live tail's stream path (useEventStream.ts reads it directly, not through request()).
    logsStreamPath: (filter: { unit?: string; level?: string; text?: string }) => {
      const params = new URLSearchParams()
      if (filter.unit) params.set('unit', filter.unit)
      if (filter.level) params.set('level', filter.level)
      if (filter.text) params.set('text', filter.text)
      return `/api/v1/admin/logs/stream?${params}`
    },
    crashLogs: () => request<{ logs: CrashLog[] }>('GET', '/api/v1/admin/crashlogs'),
    crashLog: (name: string) => request<{ name: string; content: string }>('GET', `/api/v1/admin/crashlogs/${encodeURIComponent(name)}`),
    // The script library (docs/archive/ADMINHUB_PLAN.md, A3): upload, list, delete;
    // running one goes through plans.apply like everything else that changes
    // something.
    scripts: () => request<{ scripts: AdminScript[] }>('GET', '/api/v1/admin/scripts'),
    uploadScript: (name: string, content: string) => request<AdminScript>('POST', '/api/v1/admin/scripts', { name, content }),
    deleteScript: (id: number) => request<void>('DELETE', `/api/v1/admin/scripts/${id}`),
    runScriptPlan: (id: number) => request<{ plan: Plan }>('POST', `/api/v1/admin/scripts/${id}/run/plan`),
    scriptRuns: (id: number) => request<{ runs: ScriptRun[] }>('GET', `/api/v1/admin/scripts/${id}/runs`),
    // The terminal (docs/archive/ADMINHUB_PLAN.md, A4, #36): off by default, needs
    // auth turned on and the password typed again to enable — the one
    // explicit exception to preview-and-confirm (PRINCIPLES.md), since
    // there's nothing to preview about opening a shell.
    terminalStatus: () => request<TerminalStatus>('GET', '/api/v1/admin/terminal/status'),
    enableTerminal: (password: string) => request<{ enabled: boolean }>('POST', '/api/v1/admin/terminal/enable', { password }),
    disableTerminal: () => request<{ enabled: boolean }>('POST', '/api/v1/admin/terminal/disable'),
    // Not read through request(): the iframe/browser hits this directly,
    // proxied straight to shellinaboxd.
    terminalProxyPath: '/api/v1/admin/terminal/proxy/',
    // The package browser (docs/archive/ADMINHUB_PLAN.md, A2); status "available"
    // is the feeds' catalog of packages that aren't installed.
    packages: (filter: { q?: string; category?: string; status?: string; lang?: string } = {}) => {
      const params = new URLSearchParams()
      if (filter.q) params.set('q', filter.q)
      if (filter.category) params.set('category', filter.category)
      if (filter.status) params.set('status', filter.status)
      if (filter.lang) params.set('lang', filter.lang)
      return request<{ packages: AdminPackage[]; categories: PackageCategory[]; truncated?: boolean }>('GET', `/api/v1/admin/packages?${params}`)
    },
    // Install, upgrade or remove as a plan: apt-get's own simulate run is
    // the preview. "upgrade" with no packages upgrades everything.
    packagesPlan: (action: 'install' | 'remove' | 'upgrade', packages: string[]) =>
      request<{ plan: Plan; steps: PackageStep[] }>('POST', '/api/v1/admin/packages/plan', { action, packages }),
    packagesLastRun: () => request<{ run: PackageRun | null }>('GET', '/api/v1/admin/packages/last-run'),
    // Downgrade: the older versions the feeds carry (usually none), then a plan.
    packageVersions: (name: string) => request<{ versions: string[] }>('GET', `/api/v1/admin/packages/${encodeURIComponent(name)}/versions`),
    downgradePlan: (name: string, version: string) =>
      request<{ plan: Plan; steps: PackageStep[] }>('POST', '/api/v1/admin/packages/downgrade/plan', { name, version }),
    // On-demand only — nothing sent unless this is actually called.
    explainPackage: (name: string, description: string) =>
      request<{ explanation: string }>('POST', '/api/v1/admin/packages/explain', { name, description }),
    feeds: () => request<{ feeds: AdminFeed[] }>('GET', '/api/v1/admin/feeds'),
    // Switch a feed on or off, or add one: preview, then apply.
    feedPlan: (action: 'enable' | 'disable' | 'add', name: string, url?: string) =>
      request<{ plan: Plan }>('POST', '/api/v1/admin/feeds/plan', { action, name, url }),
  },
  notifications: {
    list: (limit = 20) => request<{ notifications: Notification[]; unread: number }>('GET', `/api/v1/notifications?limit=${limit}`),
    markRead: () => request<{ unread: number }>('POST', '/api/v1/notifications/read'),
    // The X on an entry, and Clear all: the profile's own inbox only.
    dismiss: (id: number) => request<{ id: number }>('DELETE', `/api/v1/notifications/${id}`),
    clear: () => request<{ unread: number }>('POST', '/api/v1/notifications/clear'),
  },
  extensions: {
    list: () => request<{ extensions: ExtensionCard[] }>('GET', '/api/v1/extensions'),
    planAction: (id: string, actionId: string) =>
      request<{ plan: Plan }>('POST', `/api/v1/extensions/${encodeURIComponent(id)}/actions/${encodeURIComponent(actionId)}/plan`),
    settings: (id: string) => request<{ fields: ExtensionSetting[] }>('GET', `/api/v1/extensions/${encodeURIComponent(id)}/settings`),
    // Only the values the person changed; an extension keeps the rest.
    saveSettings: (id: string, values: Record<string, string>) =>
      request<{ fields: ExtensionSetting[] }>('PUT', `/api/v1/extensions/${encodeURIComponent(id)}/settings`, { values }),
  },
  // Declarative extensions (docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md, X7):
  // every change is a plan to apply with api.plans.apply.
  declExt: {
    list: () => request<{ extensions: DeclExtension[] }>('GET', '/api/v1/declarative-extensions'),
    plan: (manifest: unknown) => request<{ plan: Plan }>('POST', '/api/v1/declarative-extensions/plan', { manifest }),
    dryRun: (manifest: unknown) => request<DeclProbe>('POST', '/api/v1/declarative-extensions/dry-run', { manifest }),
    enabledPlan: (id: string, enabled: boolean) =>
      request<{ plan: Plan }>('POST', `/api/v1/declarative-extensions/${encodeURIComponent(id)}/enabled/plan`, { enabled }),
    removePlan: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/declarative-extensions/${encodeURIComponent(id)}/remove/plan`),
    secretPlan: (id: string, name: string, body: { value?: string; clear?: boolean }) =>
      request<{ plan: Plan }>('POST', `/api/v1/declarative-extensions/${encodeURIComponent(id)}/secrets/${encodeURIComponent(name)}/plan`, body),
    webhookPlan: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/declarative-extensions/${encodeURIComponent(id)}/webhook/plan`),
  },
  apps: {
    catalog: (lang: string) => request<{ apps: CatalogApp[] }>('GET', `/api/v1/apps/catalog?lang=${encodeURIComponent(lang)}`),
    search: (q: string) => request<{ results: AppSearchResult[] }>('GET', `/api/v1/apps/search?q=${encodeURIComponent(q)}`),
    manifest: (image: string) => request<AppManifest>('GET', `/api/v1/apps/manifest?image=${encodeURIComponent(image)}`),
    installed: () => request<{ apps: InstalledApp[] }>('GET', '/api/v1/apps/installed'),
    // "Set up Docker" (backend/internal/dockersetup): its state, the last
    // run's log, and the plan for whatever's still missing.
    docker: () =>
      request<{ state: DockerSetupState; version: string; lastRun: { at: string; ok: boolean; log: string } | null }>('GET', '/api/v1/apps/docker'),
    dockerSetupPlan: () => request<{ plan: Plan; steps: DockerSetupStep[] }>('POST', '/api/v1/apps/docker/setup/plan'),
    // "Uninstall Docker": deleteData = also delete the app data (default no).
    dockerUninstallPlan: (deleteData: boolean) =>
      request<{ plan: Plan; steps: DockerSetupStep[] }>('POST', '/api/v1/apps/docker/uninstall/plan', { deleteData }),
    installPlan: (req: InstallRequest) => request<{ plan: Plan }>('POST', '/api/v1/apps/install/plan', req),
    // App15: apps whose choices are on the box without containers, and the
    // install plan that brings one back with them.
    restorable: () => request<{ apps: RestorableApp[] }>('GET', '/api/v1/apps/restorable'),
    restorablePlan: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/apps/restorable/${encodeURIComponent(id)}/plan`),
    // An admin's own container (App12): turn a pasted compose file, an image
    // name or an Unraid template into the install form.
    parseCustom: (kind: 'compose' | 'image' | 'unraid', text: string, lang: string, name = '') =>
      request<{ app: ParsedApp }>('POST', '/api/v1/apps/custom/parse', { kind, text, lang, name }),
    // The disks an app can be stored on (never the box's own flash).
    storage: () => request<{ choices: AppStorageChoice[] }>('GET', '/api/v1/apps/storage'),
    removePlan: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/apps/installed/${encodeURIComponent(id)}/remove/plan`),
    start: (id: string) => request<void>('POST', `/api/v1/apps/installed/${encodeURIComponent(id)}/start`),
    stop: (id: string) => request<void>('POST', `/api/v1/apps/installed/${encodeURIComponent(id)}/stop`),
    logs: (id: string) => request<{ text: string }>('GET', `/api/v1/apps/installed/${encodeURIComponent(id)}/logs`),
    // Auto-start: a direct, reversible switch.
    setAutostart: (id: string, enabled: boolean) =>
      request<{ autostart: boolean }>('PUT', `/api/v1/apps/installed/${encodeURIComponent(id)}/autostart`, { enabled }),
    // Edit (App13): the form's values, then a plan that makes the containers again.
    editForm: (id: string, lang: string) =>
      request<AppEditView>('GET', `/api/v1/apps/installed/${encodeURIComponent(id)}/edit?lang=${encodeURIComponent(lang)}`),
    editPlan: (id: string, req: InstallRequest) =>
      request<{ plan: Plan }>('POST', `/api/v1/apps/installed/${encodeURIComponent(id)}/edit/plan`, req),
    // One update notion (App14): the count, one plan over containers and
    // packages, one container's update and roll back, the kept versions.
    updates: () => request<UpdatesView>('GET', '/api/v1/apps/updates'),
    updatesPlan: () => request<UpdatePlan>('POST', '/api/v1/apps/updates/plan'),
    updatePlan: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/apps/installed/${encodeURIComponent(id)}/update/plan`),
    rollbackPlan: (id: string) => request<{ plan: Plan }>('POST', `/api/v1/apps/installed/${encodeURIComponent(id)}/rollback/plan`),
    dropKeptPlan: () => request<{ plan: Plan }>('POST', '/api/v1/apps/docker/images/kept/plan'),
    // Clean up unused images: the list with sizes, then a plan.
    unusedImages: () => request<UnusedImages>('GET', '/api/v1/apps/docker/images'),
    pruneImagesPlan: () => request<{ plan: Plan }>('POST', '/api/v1/apps/docker/images/prune/plan'),
    // The console (docs/APPSHUB_PLAN.md, App5): same enable/disable shape
    // as admin.terminalStatus/enableTerminal/disableTerminal above, plus
    // a WebSocket path the component dials directly (browsers don't
    // route WebSocket connections through fetch/XHR).
    consoleStatus: () => request<AppConsoleStatus>('GET', '/api/v1/apps/console/status'),
    enableConsole: (password: string) => request<{ enabled: boolean }>('POST', '/api/v1/apps/console/enable', { password }),
    disableConsole: () => request<{ enabled: boolean }>('POST', '/api/v1/apps/console/disable'),
    consolePath: (id: string) => `/api/v1/apps/installed/${encodeURIComponent(id)}/console`,
  },
  library: {
    instances: () => request<{ instances: LibraryInstance[] }>('GET', '/api/v1/library/instances'),
    items: (q: LibraryItemQuery = {}) => {
      const p = new URLSearchParams()
      for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== '') p.set(k, String(v))
      const s = p.toString()
      return request<LibraryPage>('GET', `/api/v1/library/items${s ? `?${s}` : ''}`)
    },
    facets: (tab?: string) => request<LibraryFacets>('GET', `/api/v1/library/facets${tab ? `?tab=${encodeURIComponent(tab)}` : ''}`),
    continue: () => request<LibraryContinue>('GET', '/api/v1/library/continue'),
    // The box's own recordings in the library, and how many stay under Recordings only.
    box: () => request<LibraryBoxView>('GET', '/api/v1/library/box'),
    // One recognised title of the box: its recordings and the servers that have it too.
    // Mark a recording of the box as seen (the household's own note; nothing on the box changes).
    boxSeen: (path: string, seen: boolean, box?: string) =>
      request<{ path: string; seen: boolean }>('POST', `/api/v1/library/box/seen${box ? `?box=${encodeURIComponent(box)}` : ''}`, { path, seen }),
    // Every box the profile may use, as a library source (X-D1): the switch, the state, when it was read last.
    boxes: () => request<{ boxes: LibraryBoxSource[] }>('GET', '/api/v1/library/boxes'),
    // The household's switch "Show in the library" for one box (the selected box cannot go off).
    boxShow: (id: string, show: boolean) => request<{ id: string; show: boolean }>('POST', `/api/v1/library/boxes/${encodeURIComponent(id)}/show`, { show }),
    boxUnmatched: (reason?: string) =>
      request<{ items: LibraryBoxLeft[]; total: number; shown: number }>('GET', `/api/v1/library/box/unmatched${reason ? `?reason=${encodeURIComponent(reason)}` : ''}`),
    // `box` names a box that is not the selected one (the page of its recording).
    boxPage: (ref: string, box?: string) => request<LibraryBoxPage>('GET', `/api/v1/library/box/items/${encodeURIComponent(ref)}${box ? `?box=${encodeURIComponent(box)}` : ''}`),
    // The servers a title is on, and the person's correction of the match (preview first).
    sources: (instance: string, ref: string) =>
      request<LibrarySources>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/sources`),
    episodePresence: (instance: string, ref: string) =>
      request<LibraryEpisodePresence>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/episodes`),
    // Following a series: the person's intent, saved at once (it changes nothing on a server or the box).
    follow: (instance: string, ref: string) =>
      request<{ follow: LibraryFollow | null; levels: string[] }>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/follow`),
    setFollow: (instance: string, ref: string, body: { level: string; daily: boolean; paused: boolean }) =>
      request<{ follow: LibraryFollow }>('PUT', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/follow`, body),
    // The coming broadcasts of a series on the box's guide; recording one is timerPlan, then apply.
    programme: (instance: string, ref: string) =>
      request<LibraryProgramme>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/programme`),
    // SerienRecorder's marker of a series; a change is markerPlan, then plans.apply.
    marker: (instance: string, ref: string) =>
      request<LibraryMarker>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/marker`),
    markerPlan: (instance: string, ref: string, body: { action: LibraryMarkerAction; removeTimer?: boolean; fsid?: string; wlid?: string; name?: string; info?: string }) =>
      request<{ plan: Plan }>('POST', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/marker/plan`, body),
    // The household's watchlist (intent only); adding and forgetting change nothing on a server or the box.
    watchlist: () => request<{ watchlist: LibraryWatchEntry[] }>('GET', '/api/v1/library/watchlist'),
    watchAdd: (body: LibraryWatchBody) => request<{ entry: LibraryWatchEntry }>('POST', '/api/v1/library/watchlist', body),
    // The request manager (Jellyseerr): states by "film:603" / "series:1399"; a request is requestPlan, then plans.apply.
    requests: (keys: string[]) =>
      request<LibraryRequests>('GET', `/api/v1/library/requests?${keys.map((k) => `k=${encodeURIComponent(k)}`).join('&')}`),
    // The Requests tab: the manager's newest requests with a state each (twenty a page); `dreamhub` keeps those asked for through DreamHub.
    requestList: (page = 1, filter: 'all' | 'dreamhub' = 'all') =>
      request<LibraryRequestList>('GET', `/api/v1/library/requests/list?page=${page}&filter=${filter}`),
    // Titles that are not in the library, found through the request manager (twenty a page).
    discover: (q: string, page = 1) =>
      request<LibraryDiscover>('GET', `/api/v1/library/discover?q=${encodeURIComponent(q)}&page=${page}`),
    // SerienRecorder's own series search (a typed search only) and the preview of a new marker from one result.
    markerSearch: (q: string, start = 0) =>
      request<SeriesSearch>('GET', `/api/v1/library/markers/search?q=${encodeURIComponent(q)}&start=${start}`),
    markerCreatePlan: (hit: { fsid: string; wlid: string; name: string; info: string; seasons?: SeasonChoice; channels?: string[] }) =>
      request<{ plan: Plan }>('POST', '/api/v1/library/markers/plan', hit),
    // The plugin's own channel names, for the channel choice of a marker.
    markerChannels: () => request<{ available: boolean; channels: string[] }>('GET', '/api/v1/library/markers/channels'),
    // A marker's recording rules, seasons and channels; a change is markerRulesPlan, then plans.apply.
    markerRules: (fsid: string) => request<MarkerRules>('GET', `/api/v1/library/markers/${encodeURIComponent(fsid)}/rules`),
    markerRulesPlan: (fsid: string, change: MarkerRulesChange) =>
      request<{ plan: Plan }>('POST', `/api/v1/library/markers/${encodeURIComponent(fsid)}/rules/plan`, change),
    // Delete a marker by its fsid (also one made only half).
    markerRemovePlan: (fsid: string, removeTimer: boolean) =>
      request<{ plan: Plan }>('POST', '/api/v1/library/markers/remove/plan', { fsid, removeTimer }),
    // Settings → Library: does the saved address and key reach the request manager?
    requestTest: () =>
      request<{ ok: boolean; code: 'ok' | 'not_configured' | 'unauthorized' | 'unreachable'; version?: string }>('POST', '/api/v1/library/requests/test', {}),
    requestSeasons: (tmdb: number) => request<{ seasons: { number: number; episodes: number }[] }>('GET', `/api/v1/library/requests/seasons?tmdb=${tmdb}`),
    requestPlan: (body: { kind: 'film' | 'series'; tmdb?: number; ids?: string[]; title: string; seasons?: number[] }) =>
      request<{ plan: Plan }>('POST', '/api/v1/library/requests/plan', body),
    watchRemove: (key: string) => request<{ removed: string }>('DELETE', `/api/v1/library/watchlist?key=${encodeURIComponent(key)}`),
    follows: () => request<{ follows: LibraryFollowView[] }>('GET', '/api/v1/library/follows'),
    stopFollow: (instance: string, ref: string) =>
      request<{ follow: null }>('DELETE', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/follow`),
    linkPlan: (body: { op: LibraryLinkOp; instance: string; ref: string; target?: { instance: string; ref: string } }) =>
      request<{ plan: Plan }>('POST', '/api/v1/library/links/plan', body),
    // One item of one server; `meta.online` false means the answer is the index's copy.
    item: (instance: string, ref: string) =>
      request<{ item: LibraryFilm; meta: { online: boolean; syncedAt?: number } }>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}`),
    // The seasons of a series, or the episodes of a season.
    children: (instance: string, ref: string) =>
      request<{ items: LibraryFilm[]; meta: { online: boolean; syncedAt?: number } }>('GET', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/children`),
    // A preview: nothing changes until plans.apply.
    watchedPlan: (instance: string, ref: string, watched: boolean) =>
      request<{ plan: Plan }>('POST', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/watched/plan`, { watched }),
    // The same change on every server the merged title is on; the preview names each and the ones it skips.
    watchedAllPlan: (instance: string, ref: string, watched: boolean) =>
      request<{ plan: Plan }>('POST', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/watched/all`, { watched }),
    // Hands the file to the box's player; media/part pick another version or part, start (ms) where to begin (0 = the start; absent = where this server left off).
    // A link the browser can play (the file goes through DreamHub); nothing is converted.
    webPlay: (instance: string, ref: string, choice?: { media: number; part: number; start?: number }) =>
      request<{ url: string; container: string; title: string; startMs: number; videoCodec?: string; audioCodec?: string }>(
        'POST',
        `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/web-play`,
        choice ?? {},
      ),
    play: (instance: string, ref: string, choice?: { media: number; part: number; start?: number }) =>
      request<{ playing: string }>('POST', `/api/v1/library/instances/${encodeURIComponent(instance)}/items/${encodeURIComponent(ref)}/play`, choice ?? {}),
    // --- the servers themselves (Settings → Library) ---
    instanceSettings: (id: string) => request<LibraryInstanceSettings>('GET', `/api/v1/library/instances/${encodeURIComponent(id)}/settings`),
    libraries: (id: string) => request<{ libraries: LibrarySection[] }>('GET', `/api/v1/library/instances/${encodeURIComponent(id)}/libraries`),
    // Previews: nothing changes until plans.apply. `sameServer` names the server an address belongs to when it is added as another address.
    addPlan: (body: LibraryInstanceBody) => request<{ plan: Plan; sameServer?: string }>('POST', '/api/v1/library/instances/plan', body),
    instancePlan: (id: string, body: LibraryInstanceBody) =>
      request<{ plan: Plan }>('POST', `/api/v1/library/instances/${encodeURIComponent(id)}/plan`, body),
    accounts: (body: { kind: string; url: string; secret: string }) =>
      request<{ accounts: LibraryAccount[]; dialect: string }>('POST', '/api/v1/library/signin/accounts', body),
    instanceAccounts: (id: string) => request<{ accounts: LibraryAccount[]; dialect: string }>('POST', `/api/v1/library/instances/${encodeURIComponent(id)}/accounts`),
    sync: (id: string) => request<{ started: boolean }>('POST', `/api/v1/library/instances/${encodeURIComponent(id)}/sync`),
    link: (id: string) => request<{ url: string; machineId: string }>('GET', `/api/v1/library/instances/${encodeURIComponent(id)}/link`),
    plexSignIn: {
      start: () => request<PlexPin>('POST', '/api/v1/library/signin/plex'),
      check: (id: number) => request<{ state: 'waiting' | 'linked' | 'expired'; servers?: PlexServerChoice[] }>('GET', `/api/v1/library/signin/plex/${id}`),
      plan: (id: number, serverId: string, url: string) => request<{ plan: Plan; sameServer?: string }>('POST', `/api/v1/library/signin/plex/${id}/plan`, { serverId, url }),
    },
    // The stored favourites of the profile (kind `library`, key "<instance>/<ref>").
    favourites: () => request<{ favourites: Favourite[] }>('GET', '/api/v1/favourites?shape=library'),
    // A picture of one item, scaled by its server and cached by DreamHub.
    image: (instance: string, kind: string, ref: string, width: number) =>
      requestBlob(`/api/v1/library/image?instance=${encodeURIComponent(instance)}&kind=${encodeURIComponent(kind)}&ref=${encodeURIComponent(ref)}&w=${width}`),
  },
  plex: {
    status: () => request<PlexStatus>('GET', '/api/v1/plex/status'),
    sync: () => request<PlexStatus>('POST', '/api/v1/plex/sync'),
    libraries: () => request<{ libraries: PlexLibrary[]; meta: PlexMeta }>('GET', '/api/v1/plex/libraries'),
    selectLibraries: (selected: string[]) =>
      request<{ libraries: PlexLibrary[]; meta: PlexMeta }>('PUT', '/api/v1/plex/libraries', { selected }),
    items: (library: string) =>
      request<{ items: PlexItem[]; meta: PlexMeta }>('GET', `/api/v1/plex/libraries/${encodeURIComponent(library)}/items`),
    item: (key: string) =>
      request<{ item: PlexItem; children?: PlexItem[]; meta: PlexMeta }>('GET', `/api/v1/plex/items/${encodeURIComponent(key)}`),
    onDeck: () => request<{ items: PlexItem[]; meta: PlexMeta }>('GET', '/api/v1/plex/ondeck'),
    image: (path: string, width: number) =>
      requestBlob(`/api/v1/plex/image?path=${encodeURIComponent(path)}&w=${width}`),
    // One film or episode, directly (undo = the inverse call).
    setWatched: (key: string, watched: boolean) =>
      request<{ item: PlexItem }>('POST', `/api/v1/plex/items/${encodeURIComponent(key)}/watched`, { watched }),
    // A series or season: a preview, applied through plans.apply.
    watchedPlan: (key: string, watched: boolean) =>
      request<{ plan: Plan }>('POST', `/api/v1/plex/items/${encodeURIComponent(key)}/watched/plan`, { watched }),
    // media/part pick a version/part other than the first (#31: a film in
    // several versions or parts); omitted, the backend plays the first of
    // each, as before.
    play: (key: string, choice?: { media: number; part: number }) =>
      request<{ playing: string }>('POST', `/api/v1/plex/items/${encodeURIComponent(key)}/play`, choice),
    login: {
      start: () => request<PlexPin>('POST', '/api/v1/plex/login'),
      check: (id: number) =>
        request<{ state: 'waiting' | 'linked' | 'expired'; servers?: PlexServerChoice[] }>('GET', `/api/v1/plex/login/${id}`),
      use: (id: number, serverId: string, url: string) =>
        request<{ connected: string; url: string }>('POST', `/api/v1/plex/login/${id}/use`, { serverId, url }),
    },
  },
  jellyfin: {
    status: () => request<JellyfinStatus>('GET', '/api/v1/jellyfin/status'),
    sync: () => request<JellyfinStatus>('POST', '/api/v1/jellyfin/sync'),
    // The server's accounts, for choosing the one whose watched state is used.
    users: () => request<{ users: JellyfinUser[]; kind: 'jellyfin' | 'emby' }>('GET', '/api/v1/jellyfin/users'),
    libraries: () => request<{ libraries: JellyfinLibrary[]; meta: PlexMeta }>('GET', '/api/v1/jellyfin/libraries'),
    selectLibraries: (selected: string[]) =>
      request<{ libraries: JellyfinLibrary[]; meta: PlexMeta }>('PUT', '/api/v1/jellyfin/libraries', { selected }),
    items: (library: string) =>
      request<{ items: JellyfinItem[]; meta: PlexMeta }>('GET', `/api/v1/jellyfin/libraries/${encodeURIComponent(library)}/items`),
    item: (id: string) =>
      request<{ item: JellyfinItem; children?: JellyfinItem[]; meta: PlexMeta }>('GET', `/api/v1/jellyfin/items/${encodeURIComponent(id)}`),
    continueWatching: () => request<{ items: JellyfinItem[]; meta: PlexMeta }>('GET', '/api/v1/jellyfin/continue'),
    // A picture of an item (the id is the item whose picture to show).
    image: (id: string, width: number, kind: 'primary' | 'backdrop' | 'logo' = 'primary') =>
      requestBlob(`/api/v1/jellyfin/image?id=${encodeURIComponent(id)}&kind=${kind}&w=${width}`),
    // One film or episode directly; a series or season through watchedPlan.
    setWatched: (id: string, watched: boolean) =>
      request<{ item: JellyfinItem }>('POST', `/api/v1/jellyfin/items/${encodeURIComponent(id)}/watched`, { watched }),
    watchedPlan: (id: string, watched: boolean) =>
      request<{ plan: Plan }>('POST', `/api/v1/jellyfin/items/${encodeURIComponent(id)}/watched/plan`, { watched }),
    // Plays a film or episode on the box; `media` picks one of its versions.
    play: (id: string, choice?: { media: number }) =>
      request<{ playing: string }>('POST', `/api/v1/jellyfin/items/${encodeURIComponent(id)}/play`, choice ?? {}),
  },
  control: {
    screenshot: () => requestBlob('/api/v1/control/screenshot'),
    power: () => request<{ inStandby: boolean }>('GET', '/api/v1/control/power'),
    // What the box shows right now, with now/next (the "Now on the box" tile).
    current: () => request<CurrentService>('GET', '/api/v1/control/current'),
    sendKey: (code: number) => request<{ sent: number }>('POST', '/api/v1/control/key', { code }),
    zap: (serviceReference: string) => request<{ zapped: string }>('POST', '/api/v1/control/zap', { serviceReference }),
    message: (text: string, kind: 'info' | 'warning' | 'error', timeout: number) =>
      request<{ sent: boolean }>('POST', '/api/v1/control/message', { text, kind, timeout }),
  },
}
