<!--
  Backup & restore of DreamHub's own state (settings, dashboard, tokens …),
  on Settings → System. The backup downloads as a JSON file; restoring
  reads one back and previews what would change before anything is written
  (preview-and-confirm, PRINCIPLES.md). Used to live in SystemHub.
  With a password the file is sealed and may carry secrets, profiles and the
  CA; the preview groups what is kept, changed and taken over
  (docs/archive/PLAN_TAKEOVER.md, T4).
-->
<template>
  <section class="rounded-sm border border-line bg-tile p-5">
    <h2 data-fold-title class="text-[15.5px] font-semibold">{{ t('system.backup.title') }}</h2>
    <p class="mt-1 text-[13px] text-muted">{{ t('system.backup.body') }}</p>

    <!-- App6: opt-in sections beyond settings, each with its own real
         size shown before the admin includes it. -->
    <div v-if="appsSection && appsSection.items?.length" class="mt-3">
      <div class="flex items-center gap-2">
        <input id="backup-include-apps" v-model="includeApps" type="checkbox" class="rounded-sm border-line" />
        <label for="backup-include-apps" class="text-[13px] text-text">
          {{ t('system.backup.includeApps', { count: pickedItems.length, size: formatSize(appsTotalSize) }, pickedItems.length) }}
        </label>
      </div>
      <!-- Each app folder on its own: a database is in by default, an
           app's bulk files (Nextcloud's, downloads) are not. -->
      <ul v-if="includeApps" class="ms-6 mt-1.5 flex flex-col gap-1">
        <li v-for="it in appsSection.items" :key="it.id" class="flex items-center gap-2">
          <input :id="'backup-item-' + it.id" v-model="picked[it.id]" type="checkbox" class="rounded-sm border-line" />
          <label :for="'backup-item-' + it.id" class="text-[12.5px] text-muted">{{ it.name }} · {{ formatSize(it.sizeBytes) }}</label>
        </li>
      </ul>
    </div>

    <!-- IPTV: every profile's favourites and folders (not the providers). -->
    <div v-if="iptvSection && iptvSection.items?.length" class="mt-3 flex items-center gap-2">
      <input id="backup-include-iptv" v-model="includeIptv" type="checkbox" class="rounded-sm border-line" />
      <label for="backup-include-iptv" class="text-[13px] text-text">
        {{ t('system.backup.includeIptv', { size: formatSize(iptvSection.items[0].sizeBytes) }) }}
      </label>
    </div>

    <p v-if="withApps" class="mt-2 text-[12.5px] text-faint">{{ t('system.backup.appsPasswords') }}</p>

    <!-- T4 (docs/archive/PLAN_TAKEOVER.md): a password seals the whole file; only a
         sealed file may carry secrets, profiles and the CA. -->
    <fieldset class="mt-4 border-t border-line-soft pt-3">
      <legend class="text-[13px] font-semibold text-muted">{{ t('system.backup.passwordTitle') }}</legend>
      <p class="mt-1 text-[12.5px] text-faint">{{ t('system.backup.passwordBody') }}</p>
      <div class="mt-2 flex flex-wrap gap-3">
        <label class="flex min-w-0 flex-1 basis-56 flex-col gap-1 text-[12.5px] text-muted">
          {{ t('system.backup.password') }}
          <input
            v-model="password"
            type="password"
            autocomplete="new-password"
            class="rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text"
            aria-describedby="backup-password-hint"
          />
        </label>
        <label class="flex min-w-0 flex-1 basis-56 flex-col gap-1 text-[12.5px] text-muted">
          {{ t('system.backup.passwordRepeat') }}
          <input
            v-model="passwordRepeat"
            type="password"
            autocomplete="new-password"
            class="rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text"
          />
        </label>
      </div>
      <p id="backup-password-hint" class="mt-1.5 text-[12.5px]" :class="passwordHintWarn ? 'text-warn' : 'text-faint'" aria-live="polite">
        {{ passwordHint }}
      </p>
      <div class="mt-2 flex items-start gap-2">
        <input id="backup-include-secrets" v-model="includeSecrets" type="checkbox" class="mt-0.5 rounded-sm border-line" :disabled="!passwordOk" />
        <label for="backup-include-secrets" class="text-[13px]" :class="passwordOk ? 'text-text' : 'text-faint'">
          {{ t('system.backup.includeSecrets') }}
          <span class="block text-[12.5px] text-faint">{{ t('system.backup.includeSecretsBody') }}</span>
        </label>
      </div>
      <div v-if="tlsEnabled" class="mt-2 flex items-start gap-2">
        <input id="backup-include-ca" v-model="includeCa" type="checkbox" class="mt-0.5 rounded-sm border-line" :disabled="!passwordOk" />
        <label for="backup-include-ca" class="text-[13px]" :class="passwordOk ? 'text-text' : 'text-faint'">
          {{ t('system.backup.includeCa') }}
          <span class="block text-[12.5px]" :class="includeCa ? 'text-warn' : 'text-faint'">{{ t('system.backup.includeCaWarning') }}</span>
        </label>
      </div>
      <p v-if="passwordOk" class="mt-2 text-[12.5px] text-faint">{{ t('system.backup.passwordKeep') }}</p>
    </fieldset>

    <div class="mt-3 flex flex-wrap gap-2">
      <button type="button" class="btn-secondary" :disabled="!exportReady" @click="download">
        {{ t('system.backup.download') }}
      </button>
      <button
        v-if="stored"
        type="button"
        class="btn-secondary"
        :disabled="saving || !exportReady"
        @click="saveOnBox"
      >
        {{ saving ? t('system.backup.saving') : t('system.backup.saveOnBox') }}
      </button>
      <button
        type="button"
        class="btn-secondary"
        :disabled="restoring"
        @click="fileInput?.click()"
      >
        {{ restoring ? t('system.backup.restoring') : t('system.backup.restore') }}
      </button>
      <input ref="fileInput" type="file" accept="application/json" class="hidden" :aria-label="t('system.backup.restore')" @change="onFileChosen" />
    </div>
    <p v-if="restoreError" class="mt-2 text-[12.5px] text-warn">{{ restoreError }}</p>
    <p v-if="notice" class="mt-2 text-[12.5px] text-muted">{{ notice }}</p>
    <p v-if="restored" class="mt-2 text-[12.5px] text-muted">{{ t('system.backup.restored') }}</p>

    <!-- T6: the same restore, from the DreamHub on a paired box. -->
    <TakeoverFromBox :password="password" :ready="exportReady" :include="sealChoice()" @planned="onTakeoverPlanned" />

    <!-- App15: backups kept on the box itself (an app's data can be far too
         big to carry through a phone). -->
    <div v-if="stored" class="mt-4 border-t border-line-soft pt-3">
      <h3 class="text-[13px] font-semibold text-muted">{{ t('system.backup.storedTitle') }}</h3>
      <p v-if="stored.files.length === 0" class="mt-1 text-[12.5px] text-faint">{{ t('system.backup.storedEmpty') }}</p>
      <ul v-else class="mt-1.5 flex flex-col gap-1.5">
        <li v-for="f in stored.files" :key="f.name" class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[12.5px]">
          <span class="min-w-0 flex-1 basis-48 text-text">{{ formatDate(f.createdAt) }} <span class="text-faint">· {{ formatSize(f.sizeBytes) }}</span></span>
          <button type="button" class="text-accent hover:underline disabled:opacity-60" :disabled="restoring" @click="restoreStored(f.name)">{{ t('system.backup.storedRestore') }}</button>
          <button type="button" class="text-accent hover:underline" @click="downloadStored(f.name)">{{ t('system.backup.storedDownload') }}</button>
          <button v-if="deleting !== f.name" type="button" class="text-onair hover:underline" @click="deleting = f.name">{{ t('system.backup.storedDelete') }}</button>
          <button v-else type="button" class="font-semibold text-onair hover:underline" @click="deleteStored(f.name)">{{ t('system.backup.storedDeleteSure') }}</button>
        </li>
      </ul>
      <p class="mt-1.5 text-[12px] text-faint">{{ t('system.backup.storedWhere', { dir: stored.dir }) }}</p>
    </div>
    <!-- An encrypted backup: its password, asked only when it is needed. -->
    <form v-if="askPassword" class="mt-3 rounded-sm border border-line-soft bg-bg p-3" @submit.prevent="openWithPassword">
      <label class="flex flex-col gap-1 text-[13px] text-text">
        {{ t('system.backup.restorePassword') }}
        <input
          ref="restorePasswordInput"
          v-model="restorePassword"
          type="password"
          autocomplete="current-password"
          class="rounded-sm border border-line bg-field px-2 py-1.5 text-[13px] text-text"
        />
      </label>
      <div class="mt-3 flex justify-end gap-2">
        <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" @click="cancelRestore">
          {{ t('plan.cancel') }}
        </button>
        <button type="submit" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg disabled:opacity-60" :disabled="restoring || !restorePassword">
          {{ restoring ? t('system.backup.restoring') : t('system.backup.restoreOpen') }}
        </button>
      </div>
    </form>

    <div v-if="restorePlan && groups" class="mt-3">
      <PlanPreview
        :plan="previewPlan!"
        :confirm-label="t('system.backup.confirmRestore')"
        :busy="applying || restoring"
        :error="applyError"
        @confirm="applyRestore"
        @cancel="cancelRestore"
      >
        {{ t('system.backup.restorePreview', { count: restorePlan.changes.length, date: formatDate(restoreExportedAt) }, restorePlan.changes.length) }}
        <div class="mt-2 flex items-start gap-2">
          <input
            id="backup-replace-installation"
            v-model="replaceInstallation"
            type="checkbox"
            class="mt-0.5 rounded-sm border-line"
            :disabled="restoring || applying"
            @change="replan"
          />
          <label for="backup-replace-installation" class="text-[13px] text-text">
            {{ t('system.backup.replaceInstallation') }}
            <span class="block text-[12.5px] text-faint">{{ t('system.backup.replaceInstallationBody') }}</span>
          </label>
        </div>

        <h3 v-if="groups.kept.length" class="mt-3 text-[12.5px] font-semibold text-muted">{{ t('system.backup.group.kept') }}</h3>
        <ul v-if="groups.kept.length" class="mt-1 flex flex-col gap-0.5 text-[12.5px] text-text">
          <li v-for="(w, i) in groups.kept" :key="i">{{ describe(w) }}</li>
        </ul>

        <h3 v-if="hasChanged" class="mt-3 text-[12.5px] font-semibold text-muted">{{ t('system.backup.group.changed') }}</h3>
        <ul v-if="hasChanged" class="mt-1 flex flex-col gap-0.5 text-[12.5px] text-text">
          <li v-if="groups.changed.settings.length">{{ t('system.backup.changed.settings', { names: listOf(groups.changed.settings.map(settingLabel)) }) }}</li>
          <li v-if="groups.changed.dashboard">{{ t('system.backup.changed.dashboard') }}</li>
          <li v-for="id in groups.changed.sections" :key="id">{{ sectionText(id) }}</li>
        </ul>

        <template v-if="hasTaken(groups)">
          <h3 class="mt-3 text-[12.5px] font-semibold text-muted">{{ t('system.backup.group.taken') }}</h3>
          <ul class="mt-1 flex flex-col gap-0.5 text-[12.5px] text-text">
            <li v-if="groups.taken.settings.length">{{ t('system.backup.taken.settings', { names: listOf(groups.taken.settings.map(settingLabel)) }) }}</li>
            <li v-if="groups.taken.profilesReplaced.length">{{ t('system.backup.taken.profilesReplaced', { names: listOf(groups.taken.profilesReplaced) }) }}</li>
            <li v-if="groups.taken.profilesAdded.length">{{ t('system.backup.taken.profilesAdded', { names: listOf(groups.taken.profilesAdded) }) }}</li>
            <li v-for="(l, i) in groups.taken.iptv" :key="'iptv' + i">
              {{ t(l.replace ? 'system.backup.taken.iptvReplace' : 'system.backup.taken.iptvAdd', { name: l.name, address: l.address }) }}
            </li>
            <li v-for="(l, i) in groups.taken.library" :key="'library' + i">
              {{ t(l.replace ? 'system.backup.taken.libraryReplace' : 'system.backup.taken.libraryAdd', { name: l.name, address: l.address }) }}
            </li>
            <li v-if="groups.taken.ca">{{ t('system.backup.taken.ca') }}</li>
          </ul>
          <p v-if="groups.taken.profilesReplaced.length" class="mt-1 text-[12.5px] text-faint">{{ t('system.backup.taken.pinNote') }}</p>
        </template>
      </PlanPreview>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import TakeoverFromBox from '@/components/settings/TakeoverFromBox.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { usePlanError } from '@/composables/usePlanError'
import { useProblem } from '@/composables/useProblem'
import { BACKUP_PASSWORD_MIN, groupRestorePlan, hasTaken, passwordStrength, settingLabel as libSettingLabel } from '@/lib/backupRestore'
import { formatBytes, formatMoment } from '@/lib/format'
import type { BackupFile, BackupSectionsList, SealedBackupFile, Plan, StoredBackup } from '@/api/types'

// A restore changes settings: the page reloads them afterwards.
const emit = defineEmits<{ restored: [] }>()

const { t, te, locale } = useI18n()
const { timeZone } = useDisplayTimeZone()
const { planErrorMessage } = usePlanError()
const { describe } = useProblem()

function formatDate(iso: string): string {
  return formatMoment(new Date(iso), 'dateTimeShort', locale.value, timeZone.value)
}

function formatSize(bytes: number): string {
  return formatBytes(bytes, locale.value)
}

function listOf(names: string[]): string {
  return new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)
}

// A setting by its key, as the settings page calls it: "TMDB: API key".
function settingLabel(key: string): string {
  return libSettingLabel(key, t, te)
}

function sectionText(id: string): string {
  const key = `system.backup.restoreIncludes${id.charAt(0).toUpperCase()}${id.slice(1)}`
  return te(key) ? t(key) : t('system.backup.restoreIncludesOther', { name: id })
}

// App6: the "apps" backup section, if AppsHub has any installed app to
// offer — included by default (docs/APPSHUB_PLAN.md's own default),
// but always visible and always changeable, this screen's own version
// of the plan's running rule.
const sections = ref<BackupSectionsList['sections']>([])
const includeApps = ref(true)
const appsSection = computed(() => sections.value.find((s) => s.id === 'apps'))
const includeIptv = ref(true)
const iptvSection = computed(() => sections.value.find((s) => s.id === 'iptv'))
// Which app folders go in — starts from each one's own default.
const picked = ref<Record<string, boolean>>({})
const pickedItems = computed(() => appsSection.value?.items?.filter((i) => picked.value[i.id]) ?? [])
const appsTotalSize = computed(() => pickedItems.value.reduce((sum, i) => sum + i.sizeBytes, 0))

// T4: the password that seals the file. Held only in this component while
// the page is open; it goes in the request body, nowhere else.
const password = ref('')
const passwordRepeat = ref('')
const includeSecrets = ref(false)
const includeCa = ref(false)
const tlsEnabled = ref(false)
const strength = computed(() => passwordStrength(password.value))
const passwordsMatch = computed(() => password.value === passwordRepeat.value)
const passwordOk = computed(() => password.value !== '' && strength.value !== 'short' && passwordsMatch.value)
// No password, or a usable one: a half-typed password must not quietly
// give a plain file.
const exportReady = computed(() => password.value === '' || passwordOk.value)
const passwordHintWarn = computed(() => password.value !== '' && !passwordOk.value)
const passwordHint = computed(() => {
  if (password.value === '') return t('system.backup.strength.none')
  if (strength.value === 'short') return t('system.backup.strength.short', { min: BACKUP_PASSWORD_MIN })
  if (!passwordsMatch.value) return t('system.backup.strength.mismatch')
  return t(`system.backup.strength.${strength.value}`)
})
function sealChoice() {
  return { secrets: includeSecrets.value, ca: tlsEnabled.value && includeCa.value }
}

// Backups kept on the box; null when the box has no place for them.
const stored = ref<{ dir: string; files: StoredBackup[] } | null>(null)
const notice = ref('')

async function loadStored() {
  try {
    stored.value = await api.system.storedBackups()
  } catch {
    stored.value = null
  }
}

async function reloadSections() {
  try {
    sections.value = (await api.system.backupSections()).sections
    picked.value = Object.fromEntries((appsSection.value?.items ?? []).map((i) => [i.id, i.defaultIncluded]))
  } catch {
    sections.value = []
  }
}

async function loadTls() {
  try {
    tlsEnabled.value = (await api.tls()).enabled
  } catch {
    tlsEnabled.value = false
  }
}

onMounted(async () => {
  await Promise.all([reloadSections(), loadStored(), loadTls()])
})

// Apps travel as two sections that the person sees as one: the folders they
// ticked, and the list of those apps (what was chosen for each, so they can
// be installed again on a new box).
const withApps = computed(() => !!appsSection.value && includeApps.value && pickedItems.value.length > 0)
function backupArgs(): [string[] | undefined, Record<string, string[]> | undefined] {
  const names: string[] = []
  let items: Record<string, string[]> | undefined
  if (withApps.value) {
    const ids = pickedItems.value.map((i) => i.id)
    names.push('apps', 'appList')
    items = { apps: ids, appList: [...new Set(ids.map((id) => id.split('.')[0]))] }
  }
  if (iptvSection.value?.items?.length && includeIptv.value) names.push('iptv')
  return names.length ? [names, items] : [undefined, undefined]
}

function saveJSON(backup: BackupFile | SealedBackupFile, name: string) {
  const blob = new Blob([JSON.stringify(backup, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

// Downloaded client-side as a plain JSON file — the browser never needs the
// endpoint's own Content-Disposition header since fetch() already parsed
// the body.
async function download() {
  if (!exportReady.value) return
  restoreError.value = ''
  notice.value = ''
  try {
    if (password.value) {
      const backup = await api.system.backupEncrypted(password.value, ...backupArgs(), sealChoice())
      saveJSON(backup, `dreamhub-backup-${backup.exportedAt.slice(0, 10)}-encrypted.json`)
    } else {
      const backup = await api.system.backup(...backupArgs())
      saveJSON(backup, `dreamhub-backup-${backup.exportedAt.slice(0, 10)}.json`)
    }
  } catch (err) {
    restoreError.value = planErrorMessage(err)
  }
}

const saving = ref(false)
async function saveOnBox() {
  if (!exportReady.value) return
  saving.value = true
  restoreError.value = ''
  notice.value = ''
  try {
    const res = password.value
      ? await api.system.saveBackup(...backupArgs(), password.value, sealChoice())
      : await api.system.saveBackup(...backupArgs())
    notice.value = t('system.backup.saved', { name: res.file.name })
    await loadStored()
  } catch (err) {
    restoreError.value = planErrorMessage(err)
  } finally {
    saving.value = false
  }
}

async function downloadStored(name: string) {
  try {
    saveJSON(await api.system.storedBackup(name), name)
  } catch (err) {
    restoreError.value = planErrorMessage(err)
  }
}

const deleting = ref('')
async function deleteStored(name: string) {
  deleting.value = ''
  try {
    await api.system.deleteStoredBackup(name)
    notice.value = t('system.backup.storedDeleted')
    await loadStored()
  } catch (err) {
    restoreError.value = planErrorMessage(err)
  }
}

// What is being restored: an uploaded file or one kept on the box. Kept
// while the preview is open, so the "replaces the other one" tick can ask
// for a new plan from the same source.
type RestoreSource =
  | { kind: 'file'; file: BackupFile | SealedBackupFile }
  | { kind: 'stored'; name: string }
  | { kind: 'takeover'; id: string; at: string }
const source = ref<RestoreSource | null>(null)
const askPassword = ref(false)
const restorePassword = ref('')
const restorePasswordInput = ref<HTMLInputElement | null>(null)
const replaceInstallation = ref(false)

const fileInput = ref<HTMLInputElement | null>(null)
const restoring = ref(false)
const restoreError = ref('')
const restored = ref(false)
const restorePlan = ref<Plan | null>(null)
const restoreExportedAt = ref('')
const applying = ref(false)
const applyError = ref('')

const groups = computed(() => (restorePlan.value ? groupRestorePlan(restorePlan.value) : null))
// The kept / dropped notes are shown in their own group, not again as warnings.
const previewPlan = computed(() => (restorePlan.value && groups.value ? { ...restorePlan.value, warnings: groups.value.warnings } : null))
const hasChanged = computed(() => {
  const c = groups.value?.changed
  return !!c && (c.settings.length > 0 || c.dashboard || c.sections.length > 0)
})

function exportedAtOf(src: RestoreSource): string {
  if (src.kind === 'file') return src.file.exportedAt
  if (src.kind === 'takeover') return src.at
  return stored.value?.files.find((f) => f.name === src.name)?.createdAt ?? ''
}

function startRestore(src: RestoreSource) {
  restoreError.value = ''
  notice.value = ''
  restored.value = false
  restorePlan.value = null
  applyError.value = ''
  askPassword.value = false
  restorePassword.value = ''
  replaceInstallation.value = false
  source.value = src
}

async function showPasswordPrompt() {
  askPassword.value = true
  await nextTick()
  restorePasswordInput.value?.focus()
}

// Asks the backend for the restore plan of the current source.
async function plan() {
  const src = source.value
  if (!src) return
  restoring.value = true
  restoreError.value = ''
  const opts = { replaceInstallation: replaceInstallation.value, password: restorePassword.value || undefined }
  try {
    const res =
      src.kind === 'file'
        ? await api.system.restorePlan(src.file, opts)
        : src.kind === 'stored'
          ? await api.system.restoreStoredPlan(src.name, opts)
          : await api.system.takeoverRestorePlan(src.id, opts)
    if (!('plan' in res)) return // the box has confirmed already; never pending here
    askPassword.value = false
    if (res.plan.changes.length === 0) {
      restorePlan.value = null
      restoreError.value = t('system.backup.nothingToRestore')
      return
    }
    restorePlan.value = res.plan
    restoreExportedAt.value = exportedAtOf(src)
  } catch (err) {
    if (err instanceof ApiError && err.code === 'backup_password_required' && !askPassword.value) {
      restorePlan.value = null
      await showPasswordPrompt()
      return
    }
    if (!restorePlan.value) restoreError.value = planErrorMessage(err)
    else applyError.value = planErrorMessage(err)
  } finally {
    restoring.value = false
  }
}

// T6: the box confirmed and the file came over. The password stays here
// while the preview is open, as for an uploaded file.
function onTakeoverPlanned(v: { id: string; password: string; plan: Plan }) {
  startRestore({ kind: 'takeover', id: v.id, at: new Date().toISOString() })
  restorePassword.value = v.password
  if (v.plan.changes.length === 0) {
    restoreError.value = t('system.backup.nothingToRestore')
    forgetTakeover()
    return
  }
  restorePlan.value = v.plan
  restoreExportedAt.value = exportedAtOf(source.value!)
}

// The fetched file is kept on this installation for the preview; let it go.
function forgetTakeover() {
  const src = source.value
  if (src?.kind === 'takeover') void api.system.takeoverCancel(src.id).catch(() => {})
}

async function restoreStored(name: string) {
  startRestore({ kind: 'stored', name })
  await plan()
}

async function onFileChosen(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (fileInput.value) fileInput.value.value = ''
  if (!file) return
  let parsed: BackupFile | SealedBackupFile
  try {
    parsed = JSON.parse(await file.text()) as BackupFile | SealedBackupFile
  } catch {
    cancelRestore()
    restored.value = false
    notice.value = ''
    restoreError.value = t('error.plan.invalid_backup')
    return
  }
  startRestore({ kind: 'file', file: parsed })
  // An encrypted file needs its password before anything can be shown.
  if ('encrypted' in parsed && parsed.encrypted) {
    await showPasswordPrompt()
    return
  }
  await plan()
}

async function openWithPassword() {
  if (!restorePassword.value) return
  await plan()
}

async function replan() {
  applyError.value = ''
  await plan()
}

function cancelRestore() {
  forgetTakeover()
  restorePlan.value = null
  askPassword.value = false
  restorePassword.value = ''
  replaceInstallation.value = false
  source.value = null
  applyError.value = ''
}

async function applyRestore() {
  if (!restorePlan.value) return
  applying.value = true
  applyError.value = ''
  try {
    await api.plans.apply(restorePlan.value.id)
    cancelRestore()
    restored.value = true
    emit('restored')
    await Promise.all([loadStored(), reloadSections()])
  } catch (err) {
    applyError.value = planErrorMessage(err)
  } finally {
    applying.value = false
  }
}
</script>
