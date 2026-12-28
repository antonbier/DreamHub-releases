<!--
  Settings → Library: the media servers (docs/PLAN_LIBRARY.md, L3c). One row
  per server with its state, and the three things a person does with one:
  add (Plex by code sign-in, Jellyfin / Emby by address and key), change
  (name, addresses, account, libraries, play on the box, a new key) and
  remove. Every change is a preview first (`PlanPreview`) that names exactly
  what happens; the key is only ever typed in, never shown again.
-->
<template>
  <section id="servers" class="scroll-mt-4 rounded-sm border border-line bg-tile p-5" data-testid="library-servers">
    <h2 data-fold-title="always" class="text-[15.5px] font-semibold">{{ t('settings.libraryServers.title') }}</h2>
    <p class="mt-1 text-[13.5px] text-muted">{{ t('settings.libraryServers.intro') }}</p>
    <!-- The boxes' own switch is under Boxes, not here (found in the UX 4 run). -->
    <p v-if="manyBoxes" class="mt-1 text-[13.5px] text-muted" data-testid="library-boxes-pointer">
      <RouterLink to="/settings/boxes" class="text-accent hover:underline">{{ t('settings.libraryServers.boxesPointer') }}</RouterLink>
    </p>

    <p v-if="loadFailed" class="mt-3 text-[13.5px] text-warn" role="alert">{{ t('settings.libraryServers.loadFailed') }}</p>
    <p v-else-if="!loaded" class="mt-3 text-[13.5px] text-muted" role="status">{{ t('library.loading') }}</p>
    <p v-else-if="instances.length === 0 && mode.kind === 'list'" class="mt-3 text-[13.5px] text-muted">{{ t('settings.libraryServers.none') }}</p>

    <!-- The list -->
    <ul v-if="instances.length" class="mt-3 grid list-none gap-2 p-0">
      <li v-for="i in instances" :key="i.slot" class="rounded-sm border border-line-soft bg-bg p-3" :data-testid="`server-${i.slot}`">
        <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span class="inline-block h-2 w-2 shrink-0 rounded-full" :class="i.online ? 'bg-ok' : 'bg-warn'" role="img" :aria-label="stateText(i)" />
          <span class="text-[14.5px] font-semibold">{{ i.name }}</span>
          <span class="text-[12.5px] text-faint">{{ t(`settings.libraryServers.kind.${i.kind}`) }}</span>
          <span class="text-[12.5px] text-muted">{{ stateText(i) }}</span>
          <span class="text-[12.5px] text-muted">
            {{ t('library.servers.items', { count: i.items }, i.items) }}<template v-if="i.syncedAt"> · {{ t('library.servers.asOf', { when: formatWhen(i.syncedAt, locale, timeZone) }) }}</template>
          </span>
        </div>
        <div v-if="!('id' in mode) || mode.id !== i.slot" class="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-[13px]">
          <button type="button" class="text-accent hover:underline" :disabled="busy" @click="startEdit(i)" :aria-label="`${t('settings.libraryServers.edit')} – ${i.name}`">{{ t('settings.libraryServers.edit') }}</button>
          <button v-if="i.kind === 'plex'" type="button" class="text-accent hover:underline" :disabled="busy" @click="startPlex(i)" :aria-label="`${t('settings.libraryServers.signInAgain')} – ${i.name}`">{{ t('settings.libraryServers.signInAgain') }}</button>
          <button type="button" class="text-accent hover:underline" :disabled="busy || !i.id" @click="syncNow(i)" :aria-label="`${t('settings.libraryServers.sync')} – ${i.name}`">{{ t('settings.libraryServers.sync') }}</button>
          <button type="button" class="text-accent hover:underline" :disabled="busy" @click="startRemove(i)" :aria-label="`${t('settings.libraryServers.remove')} – ${i.name}`">{{ t('settings.libraryServers.remove') }}</button>
        </div>
        <p v-if="notice[i.slot]" class="mt-2 text-[12.5px] text-muted" role="status">{{ notice[i.slot] }}</p>

        <!-- Edit form -->
        <form v-if="mode.kind === 'edit' && mode.id === i.slot && form" class="mt-3 grid gap-3" @submit.prevent="previewEdit">
          <label class="grid gap-1 text-[13px] text-muted">{{ t('settings.libraryServers.form.name') }}
            <input v-model="form.name" type="text" maxlength="80" class="rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text" />
          </label>
          <label class="grid gap-1 text-[13px] text-muted">{{ t('settings.libraryServers.form.url') }}
            <input v-model="form.url" type="url" class="rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[13px] text-text" />
          </label>
          <label class="grid gap-1 text-[13px] text-muted">{{ t('settings.libraryServers.form.fallbacks') }}
            <textarea v-model="form.fallbacks" rows="2" class="rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[13px] text-text" />
            <span class="text-[12px] text-faint">{{ t('settings.libraryServers.form.fallbacksHint') }}</span>
          </label>
          <label class="grid gap-1 text-[13px] text-muted">{{ t('settings.libraryServers.form.newKey') }}
            <input v-model="form.secret" type="password" autocomplete="off" class="rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[13px] text-text" />
          </label>
          <fieldset v-if="i.kind !== 'plex'" class="grid gap-1 text-[13px] text-muted">
            <legend>{{ t('settings.libraryServers.form.account') }}</legend>
            <select v-model="form.userId" class="rounded-sm border border-line bg-field px-2 py-1.5 text-[14px] text-text" :aria-label="t('settings.libraryServers.form.account')">
              <option v-if="!accounts.length" :value="form.userId">{{ form.userId || t('settings.libraryServers.form.noAccount') }}</option>
              <option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.name }}</option>
            </select>
            <button type="button" class="justify-self-start text-accent hover:underline" :disabled="busy" @click="loadAccounts(i)">{{ t('settings.libraryServers.form.findAccounts') }}</button>
          </fieldset>
          <fieldset v-if="sections.length" class="grid gap-1">
            <legend class="text-[13px] text-muted">{{ t('settings.libraryServers.form.libraries') }}</legend>
            <template v-for="g in sectionGroups" :key="g.kind">
              <p class="mt-1 text-[12.5px] font-semibold uppercase tracking-wide text-faint" :data-testid="`library-group-${g.kind}`">{{ t(`settings.libraryServers.sectionKind.${g.kind}`) }}</p>
              <label v-for="s in g.sections" :key="s.id" class="flex items-center gap-2 ps-2 text-[13.5px] text-text">
                <input v-model="form.libraries" type="checkbox" :value="s.id" class="accent-(--dh-accent)" />
                {{ s.title }}
                <span v-if="s.items" class="text-faint">{{ s.items }}</span>
              </label>
              <p v-if="g.kind === 'music'" class="ps-2 text-[12.5px] text-faint">{{ t('settings.libraryServers.form.musicHint') }}</p>
            </template>
            <span v-if="form.libraries.length === 0" class="text-[12.5px] text-warn">{{ t('settings.libraryServers.form.atLeastOne') }}</span>
          </fieldset>
          <label class="flex items-center gap-2 text-[13.5px] text-text">
            <input v-model="form.playOnBox" type="checkbox" class="accent-(--dh-accent)" />
            {{ t('settings.libraryServers.form.playOnBox') }}
          </label>
          <div class="flex items-center gap-3">
            <button type="submit" class="btn-primary" :disabled="busy || (sections.length > 0 && form.libraries.length === 0)">{{ t('settings.libraryServers.preview') }}</button>
            <button type="button" class="text-[13px] text-muted hover:text-text" @click="cancel">{{ t('settings.page.cancel') }}</button>
          </div>
        </form>
      </li>
    </ul>

    <!-- Add: Plex sign-in -->
    <div v-if="mode.kind === 'plex'" class="mt-4 rounded-sm border border-line-soft bg-bg p-3" data-testid="plex-signin">
      <template v-if="pin && !servers">
        <p class="text-[13.5px] text-muted">{{ t('settings.plexPanel.enterCode') }}</p>
        <div class="mt-3 flex flex-wrap items-center gap-4">
          <span class="rounded-sm bg-field px-4 py-2 font-mono text-[26px] font-semibold tracking-[0.2em] text-text">{{ pin.code }}</span>
          <a :href="pin.linkUrl" target="_blank" rel="noopener noreferrer" class="text-[14px] text-accent hover:underline">plex.tv/link ↗</a>
        </div>
        <p class="mt-3 text-[12.5px] text-faint">{{ expired ? t('settings.plexPanel.expired') : t('settings.plexPanel.waiting') }}</p>
        <button v-if="expired" type="button" class="btn-primary mt-3" @click="startPlex()">{{ t('settings.plexPanel.newCode') }}</button>
      </template>
      <template v-else-if="servers">
        <p class="text-[13.5px] text-muted">{{ servers.length ? t('settings.plexPanel.chooseServer') : t('settings.plexPanel.noServers') }}</p>
        <fieldset v-for="srv in servers" :key="srv.id" class="mt-3">
          <legend class="text-[14px] font-semibold text-text">{{ srv.name }}</legend>
          <label v-for="c in srv.connections" :key="c.uri" class="mt-1.5 flex items-center gap-2 text-[13px] text-text">
            <input v-model="choice" type="radio" :value="`${srv.id}|${c.uri}`" class="accent-(--dh-accent)" />
            <span class="break-all font-mono text-[12.5px]">{{ c.uri }}</span>
            <span class="shrink-0 text-faint">{{ c.local ? t('settings.plexPanel.local') : t('settings.plexPanel.remote') }}</span>
          </label>
          <label class="mt-1.5 flex flex-wrap items-center gap-2 text-[13px] text-text">
            <input v-model="choice" type="radio" :value="`${srv.id}|custom`" class="accent-(--dh-accent)" />
            {{ t('settings.plexPanel.otherAddress') }}
            <input v-if="choice === `${srv.id}|custom`" v-model="customUrl" type="url" placeholder="https://plex.example.org" class="min-w-0 flex-1 rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[12.5px] text-text" />
          </label>
        </fieldset>
        <p class="mt-3 text-[12.5px] text-faint">{{ t('settings.plexPanel.addressHint') }}</p>
        <button type="button" class="btn-primary mt-3" :disabled="!choice || busy || (choice.endsWith('|custom') && !customUrl.trim())" @click="previewPlex">
          {{ busy ? t('settings.plexPanel.connecting') : t('settings.libraryServers.preview') }}
        </button>
      </template>
      <button type="button" class="ms-3 text-[13px] text-muted hover:text-text" @click="cancel">{{ t('settings.page.cancel') }}</button>
    </div>

    <!-- Add: Jellyfin / Emby -->
    <form v-if="mode.kind === 'jellyfin'" class="mt-4 grid gap-3 rounded-sm border border-line-soft bg-bg p-3" data-testid="jellyfin-add" @submit.prevent="findNewAccounts">
      <label class="grid gap-1 text-[13px] text-muted">{{ t('settings.libraryServers.form.url') }}
        <input v-model="jf.url" type="url" placeholder="http://192.168.1.10:8096" class="rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[13px] text-text" />
      </label>
      <label class="grid gap-1 text-[13px] text-muted">{{ t('settings.libraryServers.form.key') }}
        <input v-model="jf.secret" type="password" autocomplete="off" class="rounded-sm border border-line bg-field px-2.5 py-1.5 font-mono text-[13px] text-text" />
        <span class="text-[12px] text-faint">{{ t('settings.libraryServers.form.keyHint') }}</span>
      </label>
      <template v-if="jf.accounts">
        <fieldset class="grid gap-1">
          <legend class="text-[13.5px] text-muted">{{ jf.accounts.length ? t('settings.libraryServers.form.chooseUser') : t('settings.libraryServers.form.noUsers') }}</legend>
          <label v-for="a in jf.accounts" :key="a.id" class="flex items-center gap-2 text-[13.5px] text-text">
            <input v-model="jf.userId" type="radio" :value="a.id" class="accent-(--dh-accent)" />
            {{ a.name }}
          </label>
        </fieldset>
      </template>
      <div class="flex items-center gap-3">
        <button v-if="!jf.accounts" type="submit" class="btn-primary" :disabled="busy || !jf.url.trim() || !jf.secret.trim()">{{ t('settings.libraryServers.form.findAccounts') }}</button>
        <button v-else type="button" class="btn-primary" :disabled="busy || !jf.userId" @click="previewJellyfin">{{ t('settings.libraryServers.preview') }}</button>
        <button type="button" class="text-[13px] text-muted hover:text-text" @click="cancel">{{ t('settings.page.cancel') }}</button>
      </div>
    </form>

    <!-- The preview of whatever is about to change -->
    <div v-if="plan" class="mt-4 max-w-[70ch]" data-testid="server-plan">
      <PlanPreview :plan="plan" :confirm-label="confirmLabel" :danger="mode.kind === 'remove'" :busy="applying" :error="planError" @confirm="apply" @cancel="cancel">
        <ul class="grid list-none gap-1 p-0">
          <li v-for="(c, n) in plan.changes" :key="n">{{ describe(c) }}</li>
        </ul>
      </PlanPreview>
    </div>
    <p v-else-if="planError" class="mt-3 text-[13px] text-warn" role="alert">{{ planError }}</p>

    <div v-if="mode.kind === 'list' && !plan" class="mt-4 flex flex-wrap gap-3">
      <button type="button" class="btn-primary" :disabled="busy" @click="startPlex()">{{ t('settings.libraryServers.addPlex') }}</button>
      <button type="button" class="rounded-sm border border-line px-3 py-1.5 text-[13.5px] font-medium hover:bg-tile-2" :disabled="busy" @click="startJellyfin">{{ t('settings.libraryServers.addJellyfin') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { RouterLink } from 'vue-router'
import { useLibrary } from '@/composables/useLibrary'
import { useBoxesStore } from '@/stores/boxes'
import { usePlanError } from '@/composables/usePlanError'
import { formatWhen } from '@/lib/format'
import type {
  LibraryAccount,
  LibraryInstance,
  LibraryInstanceBody,
  LibrarySection,
  Plan,
  PlanChange,
  PlexPin,
  PlexServerChoice,
} from '@/api/types'

const { t, te, locale } = useI18n()
const boxStore = useBoxesStore()
const manyBoxes = computed(() => boxStore.boxes.length > 1)
const { planErrorMessage } = usePlanError()
const { timeZone } = useDisplayTimeZone()
const lib = useLibrary()
const instances = lib.instances
const loaded = lib.loaded
const loadFailed = lib.failed

type Mode =
  | { kind: 'list' }
  | { kind: 'edit'; id: string }
  | { kind: 'remove'; id: string }
  | { kind: 'plex'; id?: string }
  | { kind: 'jellyfin' }
const mode = ref<Mode>({ kind: 'list' })
const busy = ref(false)
const applying = ref(false)
const plan = ref<Plan | null>(null)
const planError = ref('')
const notice = reactive<Record<string, string>>({})

function stateText(i: LibraryInstance): string {
  if (i.pending) return t('settings.libraryServers.state.pending')
  if (i.online) return t('library.servers.online')
  return i.error === 'unauthorized' ? t('settings.libraryServers.state.unauthorized') : t('library.servers.offline')
}

// --- previews and their wording ---
const FIELDS = ['name', 'url', 'fallbackUrls', 'userId', 'dialect', 'libraries', 'playOnBox']
function shown(v: unknown): string {
  if (Array.isArray(v)) return v.length ? v.join(', ') : t('settings.libraryServers.preview_none')
  if (typeof v === 'boolean') return t(v ? 'settings.libraryServers.preview_yes' : 'settings.libraryServers.preview_no')
  return v === '' || v == null ? t('settings.libraryServers.preview_none') : String(v)
}
function describe(c: PlanChange): string {
  const a = (c.after ?? {}) as Record<string, unknown>
  const b = (c.before ?? {}) as Record<string, unknown>
  switch (c.type) {
    case 'library.instance.add':
      return t('settings.libraryServers.change.add', { kind: t(`settings.libraryServers.kind.${a.dialect === 'emby' ? 'emby' : String(a.kind)}`), name: String(a.name ?? ''), url: String(a.url ?? '') })
    case 'library.instance.addAddress':
      return t('settings.libraryServers.change.addAddress', { server: String(a.server ?? ''), url: String(a.url ?? '') })
    case 'library.instance.set': {
      const f = String(a.field ?? '')
      const label = FIELDS.includes(f) ? t(`settings.libraryServers.field.${f}`) : f
      return t('settings.libraryServers.change.set', { field: label, before: shown(b.value), after: shown(a.value) })
    }
    case 'library.instance.secret':
      return t('settings.libraryServers.change.secret')
    case 'library.instance.remove':
      return t('settings.libraryServers.change.remove', { name: String(b.name ?? ''), count: Number(b.items ?? 0) }, Number(b.items ?? 0))
    case 'library.instance.dormant':
      return t('settings.libraryServers.change.dormant', { favourites: Number(a.favourites ?? 0), corrections: Number(a.corrections ?? 0) })
    default:
      return c.type
  }
}
const confirmLabel = computed(() => t(`settings.libraryServers.confirm.${mode.value.kind === 'remove' ? 'remove' : plan.value?.action === 'library.instance.add' ? 'add' : 'save'}`))

function problemText(code: string): string {
  return te(`error.plan.${code}`) ? t(`error.plan.${code}`) : ''
}
function failed(err: unknown): string {
  // A Plex address that did not answer says why.
  if (err instanceof ApiError && err.code === 'plex_unreachable_at') {
    const reason = (err.details as { reason?: string } | undefined)?.reason
    if (reason && te(`settings.plexPanel.why.${reason}`)) return t(`settings.plexPanel.why.${reason}`)
  }
  if (err instanceof ApiError && problemText(err.code)) return problemText(err.code)
  return planErrorMessage(err)
}

async function showPlan(make: () => Promise<{ plan: Plan }>) {
  busy.value = true
  planError.value = ''
  try {
    plan.value = (await make()).plan
  } catch (err) {
    plan.value = null
    planError.value = failed(err)
  } finally {
    busy.value = false
  }
}

async function apply() {
  if (!plan.value) return
  applying.value = true
  planError.value = ''
  try {
    await api.plans.apply(plan.value.id)
    const slot = mode.value.kind === 'edit' || mode.value.kind === 'remove' ? mode.value.id : ''
    plan.value = null
    reset()
    await lib.refresh()
    if (slot) notice[slot] = t('settings.libraryServers.saved')
    emit('changed')
  } catch (err) {
    planError.value = failed(err)
  } finally {
    applying.value = false
  }
}

function cancel() {
  reset()
  plan.value = null
  planError.value = ''
}
function reset() {
  stopPolling()
  // Whatever Plex sign-in is still out belongs to a panel that is gone.
  plexAttempt++
  if (plexStarting) {
    plexStarting = false
    busy.value = false
  }
  mode.value = { kind: 'list' }
  form.value = null
  pin.value = null
  servers.value = null
  expired.value = false
  choice.value = ''
  customUrl.value = ''
  jf.url = ''
  jf.secret = ''
  jf.accounts = null
  jf.userId = ''
}

const emit = defineEmits<{ changed: [] }>()

// --- edit ---
interface EditForm { name: string; url: string; fallbacks: string; secret: string; userId: string; libraries: string[]; playOnBox: boolean }
const form = ref<EditForm | null>(null)
const original = ref<EditForm | null>(null)
const sections = ref<LibrarySection[]>([])
// The libraries of a server by type, in the order films, series, music (a type the server has none of is left out).
const sectionGroups = computed(() =>
  (['movie', 'show', 'music'] as const)
    .map((kind) => ({ kind, sections: sections.value.filter((x) => x.kind === kind) }))
    .filter((g) => g.sections.length > 0),
)
const accounts = ref<LibraryAccount[]>([])

async function startEdit(i: LibraryInstance) {
  cancel()
  busy.value = true
  try {
    const s = await api.library.instanceSettings(i.slot)
    let libs: LibrarySection[] = []
    try {
      libs = (await api.library.libraries(i.id || i.slot)).libraries
    } catch {
      // a server that has never answered has no libraries yet
    }
    sections.value = libs
    accounts.value = []
    // Until a music library is chosen the TV reads all of them: show them as chosen.
    const base = s.libraries.length ? s.libraries : libs.map((l) => l.id)
    const music = libs.filter((l) => l.kind === 'music').map((l) => l.id)
    const chosen = music.some((id) => base.includes(id)) ? base : [...base, ...music]
    const f: EditForm = { name: s.name, url: s.url, fallbacks: s.fallbackUrls.join('\n'), secret: '', userId: s.userId ?? '', libraries: [...chosen], playOnBox: s.playOnBox }
    original.value = { ...f, libraries: [...chosen] }
    form.value = f
    mode.value = { kind: 'edit', id: i.slot }
  } catch (err) {
    planError.value = failed(err)
  } finally {
    busy.value = false
  }
}

async function loadAccounts(i: LibraryInstance) {
  busy.value = true
  planError.value = ''
  try {
    const key = form.value?.secret.trim()
    accounts.value = (key ? await api.library.accounts({ kind: 'jellyfin', url: form.value!.url, secret: key }) : await api.library.instanceAccounts(i.slot)).accounts
  } catch (err) {
    planError.value = failed(err)
  } finally {
    busy.value = false
  }
}

function previewEdit() {
  if (mode.value.kind !== 'edit' || !form.value || !original.value) return
  const f = form.value
  const o = original.value
  const body: LibraryInstanceBody = { op: 'edit' }
  if (f.name.trim() !== o.name) body.name = f.name.trim()
  if (f.url.trim() !== o.url) body.url = f.url.trim()
  const fb = f.fallbacks.split('\n').map((x) => x.trim()).filter(Boolean)
  if (fb.join('\n') !== o.fallbacks) body.fallbackUrls = fb
  if (f.secret.trim()) body.secret = f.secret.trim()
  if (f.userId !== o.userId) body.userId = f.userId
  // Choosing every library is "no choice": the same as leaving it unset.
  if ([...f.libraries].sort().join(',') !== [...o.libraries].sort().join(',')) body.libraries = [...f.libraries]
  if (f.playOnBox !== o.playOnBox) body.playOnBox = f.playOnBox
  const id = mode.value.id
  void showPlan(() => api.library.instancePlan(id, body))
}

function startRemove(i: LibraryInstance) {
  cancel()
  mode.value = { kind: 'remove', id: i.slot }
  void showPlan(() => api.library.instancePlan(i.slot, { op: 'remove' }))
}

async function syncNow(i: LibraryInstance) {
  try {
    await api.library.sync(i.id)
    notice[i.slot] = t('settings.libraryServers.syncStarted')
  } catch (err) {
    notice[i.slot] = failed(err)
  }
}

// --- add: Jellyfin / Emby ---
const jf = reactive<{ url: string; secret: string; accounts: LibraryAccount[] | null; userId: string; dialect: string }>({ url: '', secret: '', accounts: null, userId: '', dialect: '' })
function startJellyfin() {
  cancel()
  mode.value = { kind: 'jellyfin' }
}
async function findNewAccounts() {
  busy.value = true
  planError.value = ''
  try {
    const res = await api.library.accounts({ kind: 'jellyfin', url: jf.url.trim(), secret: jf.secret.trim() })
    jf.accounts = res.accounts
    jf.dialect = res.dialect
    jf.userId = res.accounts.length === 1 ? res.accounts[0].id : ''
  } catch (err) {
    planError.value = failed(err)
  } finally {
    busy.value = false
  }
}
function previewJellyfin() {
  void showPlan(() => api.library.addPlan({ kind: 'jellyfin', url: jf.url.trim(), secret: jf.secret.trim(), userId: jf.userId, dialect: jf.dialect }))
}

// --- add: Plex sign-in (also "sign in again" for a server that is there) ---
const pin = ref<PlexPin | null>(null)
const expired = ref(false)
const servers = ref<PlexServerChoice[] | null>(null)
const choice = ref('')
const customUrl = ref('')
let poll: ReturnType<typeof setInterval> | undefined
// Each sign-in attempt has a number; Cancel, a restart and leaving the page
// all move it on, and a late answer of an older attempt is dropped (report L02).
let plexAttempt = 0
let plexStarting = false
let checking = false

function stopPolling() {
  clearInterval(poll)
  poll = undefined
}
onBeforeUnmount(() => {
  plexAttempt++
  stopPolling()
})

async function startPlex(again?: LibraryInstance) {
  cancel()
  const mine = ++plexAttempt
  mode.value = { kind: 'plex', id: again?.slot }
  busy.value = true
  plexStarting = true
  try {
    const started = await api.library.plexSignIn.start()
    if (mine !== plexAttempt) return
    pin.value = started
    expired.value = false
    poll = setInterval(checkPin, 2000)
  } catch (err) {
    if (mine !== plexAttempt) return
    planError.value = failed(err)
    mode.value = { kind: 'list' }
  } finally {
    if (mine === plexAttempt) {
      plexStarting = false
      busy.value = false
    }
  }
}

async function checkPin() {
  if (!pin.value || checking) return
  const mine = plexAttempt
  checking = true
  try {
    const res = await api.library.plexSignIn.check(pin.value.id)
    if (mine !== plexAttempt) return
    if (res.state === 'expired') {
      expired.value = true
      stopPolling()
    } else if (res.state === 'linked') {
      stopPolling()
      servers.value = res.servers ?? []
      const first = servers.value[0]
      const local = first?.connections.find((c) => c.local) ?? first?.connections[0]
      if (first && local) choice.value = `${first.id}|${local.uri}`
    }
  } catch {
    // plex.tv hiccup: the next check tries again
  } finally {
    checking = false
  }
}

function previewPlex() {
  if (!pin.value) return
  const id = pin.value.id
  const [serverId, uri] = choice.value.split('|')
  const url = uri === 'custom' ? customUrl.value.trim() : uri
  void showPlan(() => api.library.plexSignIn.plan(id, serverId, url))
}

onMounted(() => {
  void lib.refresh()
})
</script>
