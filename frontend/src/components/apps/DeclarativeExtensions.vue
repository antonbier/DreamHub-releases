<!--
  Declarative extensions (docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md, X7):
  extensions that are only a manifest DreamHub interprets itself. This panel
  creates (form, file or paste), probes, changes (with a diff of what the change
  widens), pauses and removes them, enters their secrets and makes the webhook
  URL. Every change is a plan the person confirms; a probe reads the sources
  once and runs no action. Secret values are typed into a password field, go
  into one request and are never shown again; the webhook URL appears once.
-->
<template>
  <section class="mt-8" data-test="declarative">
    <div class="flex items-center gap-2">
      <h2 class="text-[15px] font-semibold text-text">{{ t('extensions.manage.title') }}</h2>
      <button type="button" class="ms-auto rounded-sm px-2 py-1 text-[12.5px] text-accent hover:bg-tile-2" @click="startNew">
        {{ t('extensions.manage.add') }}
      </button>
    </div>
    <p class="mt-1 text-[13px] text-muted">{{ t('extensions.manage.intro') }}</p>
    <p v-if="error" class="mt-2 text-[12.5px] text-warn">{{ error }}</p>

    <ul class="mt-3 flex flex-col gap-3">
      <li v-for="e in items" :key="e.id" class="rounded-sm border border-line bg-tile p-3" data-test="decl-item">
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-[14px] font-semibold text-text">{{ e.name }}</h3>
          <span class="rounded-sm bg-tile-2 px-1.5 py-0.5 text-[11.5px] text-muted">{{ t('extensions.widgets.declarative') }}</span>
          <span v-if="!e.enabled" class="rounded-sm bg-tile-2 px-1.5 py-0.5 text-[11.5px] text-warn">{{ t('extensions.widgets.paused') }}</span>
          <div class="ms-auto flex flex-wrap gap-1 text-[12.5px]">
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" @click="open = open === e.id ? null : e.id">
              {{ open === e.id ? t('extensions.manage.hide') : t('extensions.manage.show') }}
            </button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="edit" @click="edit(e)">{{ t('extensions.manage.edit') }}</button>
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="toggle" @click="planEnabled(e)">
              {{ e.enabled ? t('extensions.manage.pause') : t('extensions.manage.resume') }}
            </button>
            <button type="button" class="rounded-sm px-2 py-1 text-onair hover:bg-tile-2" data-test="remove" @click="planRemove(e)">{{ t('extensions.manage.remove') }}</button>
          </div>
        </div>
        <DeclSummaryList v-if="open === e.id" class="mt-2" :summary="e.summary" />

        <p v-if="e.secrets.some((x) => !x.set)" class="mt-2 text-[12.5px] text-warn" data-test="needs-secret">{{ t('extensions.manage.needsSecret') }}</p>
        <ul v-if="e.secrets.length > 0" class="mt-2 flex flex-col gap-1.5">
          <li v-for="s in e.secrets" :key="s.name" class="flex flex-wrap items-center gap-2 text-[13px]">
            <span class="text-text">{{ s.name }}</span>
            <span :class="s.set ? 'text-ok' : 'text-warn'">{{ s.set ? t('extensions.manage.secretSet') : t('extensions.manage.secretUnset') }}</span>
            <input
              v-model="secretValues[e.id + '/' + s.name]"
              type="password"
              autocomplete="off"
              class="min-w-[10rem] flex-1 rounded-sm border border-line bg-field px-2 py-1 text-[13px]"
              :aria-label="t('extensions.manage.secretValue', { name: s.name })"
              :placeholder="t('extensions.manage.secretValue', { name: s.name })"
            />
            <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-50" :disabled="!secretValues[e.id + '/' + s.name]" data-test="secret-save" @click="planSecret(e, s.name, false)">
              {{ t('extensions.manage.secretSave') }}
            </button>
            <button v-if="s.set" type="button" class="rounded-sm px-2 py-1 text-muted hover:bg-tile-2" @click="planSecret(e, s.name, true)">{{ t('extensions.manage.secretClear') }}</button>
          </li>
        </ul>

        <p v-if="e.secrets.length > 0" class="mt-1 text-[12px] text-faint">{{ t('extensions.manage.secretPlain') }}</p>

        <div v-if="e.webhook" class="mt-2 flex flex-wrap items-center gap-2 text-[13px]">
          <span class="text-text">{{ t('extensions.manage.webhook', { event: e.webhook.event }) }}</span>
          <span :class="e.webhook.set ? 'text-ok' : 'text-warn'">{{ e.webhook.set ? t('extensions.manage.webhookSet') : t('extensions.manage.webhookUnset') }}</span>
          <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2" data-test="webhook" @click="planWebhook(e)">
            {{ e.webhook.set ? t('extensions.manage.webhookRotate') : t('extensions.manage.webhookCreate') }}
          </button>
        </div>
        <div v-if="hookUrl && hookFor === e.id" class="mt-2 rounded-sm border border-line-soft bg-bg p-3" role="status" data-test="hook-url">
          <p class="text-[13px] text-text">{{ t('extensions.manage.hookMade', { name: e.name }) }} {{ t('extensions.manage.hookOnce') }}</p>
          <code class="mt-1 block break-all text-[12.5px]">{{ hookUrl }}</code>
          <div class="mt-2 flex gap-2">
            <button type="button" class="rounded-sm bg-accent px-3 py-1.5 text-[13px] font-semibold text-bg" data-test="hook-copy" @click="copyHook">
              {{ copied ? t('extensions.manage.copied') : t('extensions.manage.copy') }}
            </button>
            <button type="button" class="rounded-sm px-3 py-1.5 text-[13px] text-text hover:bg-field" @click="hookUrl = ''">{{ t('extensions.manage.hookDone') }}</button>
          </div>
        </div>
      </li>
    </ul>
    <p v-if="items.length === 0 && !editing && !error" class="mt-3 text-[13px] text-faint">{{ t('extensions.manage.none') }} {{ t('extensions.manage.noneHint') }}</p>

    <!-- Create / change -->
    <div v-if="editing" ref="editorEl" class="mt-4 max-w-3xl rounded-sm border border-line bg-tile p-3" data-test="editor">
      <h3 ref="editorTitle" tabindex="-1" class="text-[14px] font-semibold text-text outline-none">{{ editingId ? t('extensions.manage.changeTitle') : t('extensions.manage.newTitle') }}</h3>
      <div v-if="!editingId" class="mt-2 grid gap-2 sm:grid-cols-3">
        <label class="flex flex-col text-[12.5px] text-muted">
          {{ t('extensions.manage.fieldName') }}
          <input v-model="formName" class="rounded-sm border border-line bg-field px-2 py-1 text-[13px] text-text" maxlength="100" />
        </label>
        <label class="flex flex-col text-[12.5px] text-muted">
          {{ t('extensions.manage.fieldId') }}
          <input v-model="formId" class="rounded-sm border border-line bg-field px-2 py-1 text-[13px] text-text" maxlength="40" placeholder="my-plug" :aria-invalid="idProblem ? 'true' : undefined" aria-describedby="decl-id-help" />
          <span id="decl-id-help" class="mt-0.5 text-[11.5px]" :class="idProblem ? 'text-warn' : 'text-faint'" data-test="id-help">{{ idProblem ? t('extensions.manage.idRule') : t('extensions.manage.idHelp') }}</span>
        </label>
        <label class="flex flex-col text-[12.5px] text-muted">
          {{ t('extensions.manage.fieldHost') }}
          <input v-model="formHost" class="rounded-sm border border-line bg-field px-2 py-1 text-[13px] text-text" placeholder="192.168.1.40" />
        </label>
        <button type="button" class="rounded-sm px-2 py-1 text-start text-[12.5px] text-accent hover:bg-tile-2 sm:col-span-3" data-test="skeleton" @click="skeleton">
          {{ t('extensions.manage.skeleton') }}
        </button>
      </div>
      <label class="mt-2 flex flex-col text-[12.5px] text-muted">
        {{ t('extensions.manage.manifest') }}
        <textarea
          v-model="text"
          rows="12"
          spellcheck="false"
          class="rounded-sm border border-line bg-field p-2 font-mono text-[12.5px] text-text"
          data-test="manifest"
        />
      </label>
      <div class="mt-2 flex flex-wrap items-center gap-2 text-[13px]">
        <label class="cursor-pointer rounded-sm px-2 py-1 text-accent hover:bg-tile-2 focus-within:outline focus-within:outline-2 focus-within:outline-accent">
          {{ t('extensions.manage.import') }}
          <input type="file" accept="application/json,.json" class="sr-only" data-test="file" @change="onFile" />
        </label>
        <button type="button" class="rounded-sm px-2 py-1 text-accent hover:bg-tile-2 disabled:opacity-50" :disabled="busy || !text.trim() || !!pending" data-test="probe" @click="probe">
          {{ t('extensions.manage.probe') }}
        </button>
        <button type="button" class="rounded-sm bg-accent px-3 py-1.5 font-semibold text-bg disabled:opacity-50" :disabled="busy || !text.trim() || !!pending" data-test="review" @click="review">
          {{ t('extensions.manage.review') }}
        </button>
        <button type="button" class="rounded-sm px-3 py-1.5 text-text hover:bg-field" :disabled="!!pending && !pending.done" @click="closeEditor">{{ t('extensions.manage.closeEditor') }}</button>
      </div>
      <p class="mt-1 text-[12px] text-faint">{{ t('extensions.manage.probeNote') }}</p>
      <ul v-if="issues.length > 0" class="mt-2 flex flex-col gap-0.5 text-[12.5px] text-warn" data-test="issues">
        <li v-for="(i, n) in issues" :key="n"><template v-if="i.path && i.path !== '$'">{{ i.path }}: </template>{{ i.message }}</li>
      </ul>

      <div v-if="probeResult" class="mt-3" data-test="probe-result">
        <h4 class="text-[13px] font-semibold text-text">{{ t('extensions.manage.probeTitle') }}</h4>
        <ul class="mt-1 flex flex-col gap-0.5 text-[13px]">
          <li v-for="s in probeResult.sources" :key="s.source">
            <span class="text-text">{{ s.source }}</span>
            <span v-if="s.reachable" class="text-ok"> — {{ t('extensions.manage.probeOk') }}</span>
            <span v-else class="text-warn"> — {{ t('extensions.manage.probeFailed', { code: codeText(s.code) }) }}</span>
            <span v-if="s.reachable" class="text-muted">: {{ Object.entries(s.fields ?? {}).map(([k, v]) => k + ' = ' + String(v)).join(', ') }}</span>
          </li>
        </ul>
        <ExtensionWidgets v-if="probeResult.card.widgets.length > 0" class="mt-2" :widgets="probeResult.card.widgets" :columns="probeResult.card.columns" :busy="true" :time-zone="timeZone" />
      </div>
    </div>

    <!-- The plan -->
    <div v-if="pending" ref="planEl" class="mt-3 max-w-3xl">
      <p v-if="pending.done" class="flex items-center gap-1.5 text-[13px] text-ok" role="status"><span class="h-1.5 w-1.5 rounded-full bg-ok" />{{ pending.doneText || t('extensions.done') }}</p>
      <PlanPreview
        v-else
        :plan="pending.plan"
        :confirm-label="t('extensions.confirm')"
        :busy="pending.applying"
        :error="pending.error"
        :danger="pending.danger"
        @confirm="apply"
        @cancel="pending = null"
      >
        <ExtensionPlanDetails :changes="pending.plan.changes" />
      </PlanPreview>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, ApiError } from '@/api/client'
import PlanPreview from '@/components/PlanPreview.vue'
import DeclSummaryList from '@/components/extensions/DeclSummaryList.vue'
import ExtensionPlanDetails from '@/components/extensions/ExtensionPlanDetails.vue'
import ExtensionWidgets from '@/components/extensions/ExtensionWidgets.vue'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useFriendlyError } from '@/composables/useFriendlyError'
import { jsonErrorPlace } from '@/lib/jsonError'
import { usePlanError } from '@/composables/usePlanError'
import type { DeclExtension, DeclProbe, Plan } from '@/api/types'

const emit = defineEmits<{ changed: [] }>()
const { t, te } = useI18n()
const { friendly } = useFriendlyError()
const { planErrorMessage } = usePlanError()
const { timeZone } = useDisplayTimeZone()

const items = ref<DeclExtension[]>([])
const open = ref<string | null>(null)
const error = ref('')
const busy = ref(false)

const editing = ref(false)
const editingId = ref('')
const text = ref('')
const formName = ref('')
const formId = ref('')
const formHost = ref('')
const issues = ref<{ path: string; message: string }[]>([])
const probeResult = ref<DeclProbe | null>(null)
const secretValues = ref<Record<string, string>>({})

type Pending = { plan: Plan; applying?: boolean; done?: boolean; doneText?: string; error?: string; danger?: boolean; webhookFor?: string }
const pending = ref<Pending | null>(null)
const hookUrl = ref('')
const hookFor = ref('')
const copied = ref(false)

async function load() {
  try {
    items.value = (await api.declExt.list()).extensions
    error.value = ''
  } catch (err) {
    error.value = friendly(err).text
  }
}
onMounted(load)

// The editor opens below the whole list: bring it into view and put the focus
// in it, or on a phone nothing seems to happen.
const editorEl = ref<HTMLElement | null>(null)
const editorTitle = ref<HTMLElement | null>(null)
const planEl = ref<HTMLElement | null>(null)
async function showEditor() {
  await nextTick()
  editorEl.value?.scrollIntoView?.({ block: 'start' })
  editorTitle.value?.focus({ preventScroll: true })
}
function startNew() {
  editing.value = true
  editingId.value = ''
  text.value = ''
  issues.value = []
  probeResult.value = null
  pending.value = null
  void showEditor()
}
function edit(e: DeclExtension) {
  editing.value = true
  editingId.value = e.id
  text.value = JSON.stringify(e.manifest, null, 2)
  issues.value = []
  probeResult.value = null
  pending.value = null
  void showEditor()
}

// An answer belongs to the manifest it was got with.
watch(text, () => {
  probeResult.value = null
  issues.value = []
})

// The id rule the box applies (internal/extdecl), said while typing instead of
// after "Review".
const ID_RULE = /^[a-z][a-z0-9-]{1,39}$/
const idProblem = computed(() => formId.value.trim() !== '' && !ID_RULE.test(formId.value.trim()))

// A source's failure code in words; an unknown code is shown as it is.
function codeText(code?: string): string {
  if (!code) return ''
  return te(`extensions.manage.code.${code}`) ? t(`extensions.manage.code.${code}`) : code
}

function closeEditor() {
  editing.value = false
  text.value = ''
  issues.value = []
  probeResult.value = null
}

function skeleton() {
  const host = formHost.value.trim()
  const doc = {
    manifest: 1,
    id: formId.value.trim(),
    name: formName.value.trim(),
    hosts: host ? [host] : [],
    sources: host
      ? [{ id: 'status', http: { url: `http://${host}/status` }, every: 30, pick: { value: '$.value' } }]
      : [],
    widgets: host ? [{ type: 'value', label: formName.value.trim() || 'Value', source: 'status.value' }] : [],
  }
  text.value = JSON.stringify(doc, null, 2)
}

async function onFile(ev: Event) {
  const f = (ev.target as HTMLInputElement).files?.[0]
  if (!f) return
  if (f.size > 40 * 1024) {
    issues.value = [{ path: '$', message: t('extensions.manage.tooLarge') }]
    return
  }
  text.value = await f.text()
  editingId.value = ''
  issues.value = []
}

// The text is parsed only to put it into the request; the box validates it.
function parsed(): unknown | undefined {
  try {
    return JSON.parse(text.value)
  } catch {
    const at = jsonErrorPlace(text.value)
    issues.value = [{ path: '$', message: at ? `${t('extensions.manage.notJson')} ${t('extensions.manage.atPlace', { line: at.line, column: at.column })}` : t('extensions.manage.notJson') }]
    return undefined
  }
}

function showIssues(err: unknown): boolean {
  if (err instanceof ApiError && err.code === 'invalid_extension') {
    const d = err.details as { issues?: { path: string; message: string }[] } | undefined
    issues.value = d?.issues ?? []
    return true
  }
  return false
}

async function probe() {
  issues.value = []
  const doc = parsed()
  if (doc === undefined) return
  busy.value = true
  try {
    probeResult.value = await api.declExt.dryRun(doc)
  } catch (err) {
    probeResult.value = null
    if (!showIssues(err)) error.value = friendly(err).text
  } finally {
    busy.value = false
  }
}

async function review() {
  issues.value = []
  const doc = parsed()
  if (doc === undefined) return
  busy.value = true
  try {
    pending.value = { plan: (await api.declExt.plan(doc)).plan }
    await nextTick()
    planEl.value?.scrollIntoView?.({ block: 'nearest' })
  } catch (err) {
    if (!showIssues(err)) error.value = planErrorMessage(err)
  } finally {
    busy.value = false
  }
}

async function plan(p: Promise<{ plan: Plan }>, extra: Partial<Pending> = {}) {
  try {
    pending.value = { plan: (await p).plan, ...extra }
    error.value = ''
  } catch (err) {
    error.value = planErrorMessage(err)
  }
}
const planEnabled = (e: DeclExtension) => plan(api.declExt.enabledPlan(e.id, !e.enabled))
const planRemove = (e: DeclExtension) => plan(api.declExt.removePlan(e.id), { danger: true })
const planWebhook = (e: DeclExtension) => plan(api.declExt.webhookPlan(e.id), { webhookFor: e.id })
function planSecret(e: DeclExtension, name: string, clear: boolean) {
  const key = e.id + '/' + name
  return plan(api.declExt.secretPlan(e.id, name, clear ? { clear: true } : { value: secretValues.value[key] }))
}

async function apply() {
  const p = pending.value
  if (!p) return
  pending.value = { ...p, applying: true, error: undefined }
  try {
    const res = await api.plans.apply(p.plan.id)
    // The value was in the request only; do not keep it around.
    secretValues.value = {}
    const path = res.data?.path
    if (p.webhookFor && typeof path === 'string') {
      hookUrl.value = window.location.origin + path
      hookFor.value = p.webhookFor
      copied.value = false
    }
    pending.value = { plan: p.plan, done: true, doneText: p.webhookFor && typeof path === 'string' ? t('extensions.manage.hookMadeShort') : undefined }
    if (p.plan.action === 'extension.declarative.create' || p.plan.action === 'extension.declarative.update') closeEditor()
    await load()
    emit('changed')
    window.setTimeout(() => {
      if (pending.value?.done) pending.value = null
    }, 4000)
  } catch (err) {
    pending.value = { ...p, applying: false, error: planErrorMessage(err) }
  }
}

async function copyHook() {
  try {
    await navigator.clipboard.writeText(hookUrl.value)
    copied.value = true
  } catch {
    copied.value = false
  }
}
</script>
