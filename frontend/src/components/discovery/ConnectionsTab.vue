<!--
  AI Center → Connect (docs/archive/assistant/UX_PLAN.md, U4; artboard 4): the two
  ways to use AI side by side, a three-step wizard that creates an external
  (MCP) connection and shows the command for the chosen client built from the
  real endpoint and the real token (shown once), a "Test connection" that
  reads the token's last-used time, and per-token toggles grouped as look
  things up / make proposals / sensitive data, saved on each change. An
  assistant token can read and propose, never apply (apitoken kinds), so this
  tab manages reach only.
-->
<template>
  <div class="mt-5">
    <!-- The first thing that is missing comes first (review of 2026-12-06): without the switch nothing below works. -->
    <div v-if="mcpEnabled === false" class="mb-4 rounded-sm border border-warn px-3.5 py-2.5 text-[13px] text-warn" role="status" data-test="endpoint-off">
      <p>{{ t('connections.wizard.endpointOff', { allow: t('settings.mcp.enabled'), section: t('settings.mcp.title') }) }}</p>
      <p class="mt-1">
        <RouterLink to="/settings/ai#setting-mcp.enabled" class="text-accent hover:underline" data-test="endpoint-off-link">{{ t('connections.wizard.endpointOffLink') }}</RouterLink>
        · <span class="text-muted">{{ t('connections.wizard.endpointOffBack') }}</span>
      </p>
    </div>
    <p class="text-[13.5px] text-muted">{{ t('connections.intro') }}</p>

    <section class="mt-5" :aria-label="t('connections.compare')">
      <h2 class="text-[15.5px] font-semibold text-text">{{ t('connections.compare') }}</h2>
      <div class="mt-3 grid gap-3 md:grid-cols-2">
        <article class="rounded-sm border border-line bg-tile p-4" data-test="card-builtin">
          <h3 class="text-[14.5px] font-semibold text-text">{{ t('connections.builtin.title') }}</h3>
          <p class="mt-1 text-[13px] text-muted">{{ t('connections.builtin.lead') }}</p>
          <ul class="mt-3 flex flex-col gap-1 text-[13px] text-text">
            <li>{{ t('connections.builtin.where') }}</li>
            <li>{{ t(aiStatus?.provider === 'compatible' ? 'connections.builtin.whoOwn' : 'connections.builtin.who') }}</li>
            <li>{{ t('connections.builtin.can') }}</li>
            <li class="text-muted">{{ t('connections.builtin.cannot') }}</li>
          </ul>
          <p class="mt-3 text-[12.5px] text-muted" data-test="builtin-status">
            <span class="font-semibold text-text">{{ t('connections.builtin.status') }}</span> ·
            <template v-if="aiStatus?.configured">{{ t('connections.builtin.ready', { provider: providerName, pct: budgetPct }) }}</template>
            <template v-else>{{ t('connections.builtin.notReady') }}</template>
          </p>
          <RouterLink :to="{ path: '/discovery', query: { tab: 'assistant' } }" class="btn-secondary mt-3 inline-block">{{ t('connections.builtin.open') }}</RouterLink>
        </article>
        <article class="rounded-sm border border-line bg-tile p-4" data-test="card-external">
          <h3 class="text-[14.5px] font-semibold text-text">{{ t('connections.external.title') }}</h3>
          <p class="mt-1 text-[13px] text-muted">{{ t('connections.external.lead') }}</p>
          <ul class="mt-3 flex flex-col gap-1 text-[13px] text-text">
            <li>{{ t('connections.external.where') }}</li>
            <li>{{ t('connections.external.who') }}</li>
            <li>{{ t('connections.external.can') }}</li>
            <li class="text-muted">{{ t('connections.external.only') }}</li>
          </ul>
          <p class="mt-3 text-[12.5px] text-muted" data-test="external-status">
            <span class="font-semibold text-text">{{ t('connections.external.status') }}</span> ·
            <template v-if="externalUsed.length">{{ t('connections.external.active', { n: externalUsed.length, name: externalUsed[0].name, when: formatDate(externalUsed[0].lastUsedAt!) }) }}</template>
            <template v-else>{{ t('connections.external.none') }}</template>
          </p>
        </article>
      </div>
    </section>

    <section class="mt-8" aria-labelledby="wizard-title">
      <h2 id="wizard-title" class="text-[15.5px] font-semibold text-text">
        {{ t('connections.wizard.title') }} <span class="text-[12px] font-normal text-faint">· {{ t('connections.wizard.steps') }}</span>
      </h2>
      <div class="mt-3">
        <h3 class="text-[13.5px] font-semibold text-text">{{ t('connections.wizard.step1') }}</h3>
        <div class="mt-2 flex flex-wrap gap-2" role="group" :aria-label="t('connections.wizard.step1')">
          <button
            v-for="c in MCP_CLIENTS"
            :key="c"
            type="button"
            class="rounded-sm border px-3 py-1.5 text-[13px]"
            :class="client === c ? 'border-accent bg-field text-text' : 'border-line text-muted hover:text-text'"
            :aria-pressed="client === c"
            :data-test="`client-${c}`"
            @click="client = c"
          >
            {{ t(`connections.clients.${c}`) }}
          </button>
        </div>
      </div>

      <div class="mt-5">
        <h3 class="text-[13.5px] font-semibold text-text">{{ t('connections.wizard.step2') }}</h3>
        <p class="mt-1 text-[12.5px] text-muted">{{ t('connections.wizard.step2hint') }}</p>
        <form v-if="!created" class="mt-3 flex flex-wrap items-center gap-2" @submit.prevent="create">
          <input
            v-model="newName"
            type="text"
            :aria-label="t('connections.wizard.name')"
            :placeholder="t('connections.wizard.namePlaceholder')"
            class="max-w-[240px] flex-1 rounded-sm border border-line bg-field px-2.5 py-1.5 text-[14px] text-text"
          />
          <button type="submit" class="btn-primary shrink-0" :disabled="!newName.trim() || creating">{{ t('connections.wizard.create') }}</button>
        </form>
        <p v-if="!created" class="mt-2 text-[12.5px] text-faint">{{ t('connections.wizard.needsCreate') }}</p>
        <div v-else class="mt-3 rounded-sm border border-accent bg-field p-3.5" data-test="snippet">
          <p class="mb-2 text-[12.5px] text-muted">{{ t(`connections.where.${snippet!.where}`) }}</p>
          <pre class="overflow-x-auto whitespace-pre rounded-sm bg-tile px-2 py-1.5 font-mono text-[12.5px] text-text" dir="ltr" data-test="snippet-text">{{ snippet!.text }}</pre>
          <p class="mt-2 text-[12.5px] text-warn">{{ t('connections.createdOnce') }}</p>
          <div class="mt-2 flex items-center gap-4">
            <button type="button" class="btn-secondary" data-test="copy" @click="copy">{{ copied ? t('connections.wizard.copied') : t('connections.wizard.copy') }}</button>
            <button type="button" class="text-[12.5px] text-muted hover:text-text" data-test="dismiss" @click="dismiss">{{ t('connections.dismiss') }}</button>
          </div>
        </div>
      </div>

      <div class="mt-5">
        <h3 class="text-[13.5px] font-semibold text-text">{{ t('connections.wizard.step3') }}</h3>
        <div class="mt-2 flex flex-wrap items-center gap-3">
          <button type="button" class="btn-secondary" :disabled="!lastCreated || testing" data-test="test" @click="testConnection">
            {{ testing ? t('connections.wizard.testing') : t('connections.wizard.test') }}
          </button>
          <p v-if="testResult" class="text-[12.5px]" :class="testResult.ok ? 'text-ok' : 'text-muted'" role="status" data-test="test-result">
            {{ testResult.ok ? t('connections.wizard.connected', { name: testResult.name, when: testResult.when }) : t('connections.wizard.waiting') }}
          </p>
        </div>
      </div>
      <p class="mt-5 text-[12.5px] text-faint">{{ t('connections.wizard.unsupported') }}</p>
      <p v-if="error" class="mt-2 text-[12.5px] text-warn" role="alert">{{ error }}</p>
    </section>

    <section class="mt-8">
      <h2 class="text-[15.5px] font-semibold text-text">{{ t('connections.tokens') }}</h2>
      <p v-if="loading" class="mt-2 text-[13px] text-muted">{{ t('common.loading') }}</p>
      <p v-else-if="assistantTokens.length === 0" class="mt-2 text-[13px] text-faint">{{ t('connections.noTokens') }}</p>
      <ul v-else class="mt-2 flex flex-col">
        <li v-for="token in assistantTokens" :key="token.id" class="border-b border-line-soft py-4 last:border-none" :data-test="`token-${token.id}`">
          <div class="flex flex-wrap items-center gap-3">
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[14px] text-text">{{ token.name }} <span class="text-[12px] text-faint">· {{ t(`connections.kind.${token.kind}`) }}</span></span>
              <span class="block text-[12px] text-faint">{{ token.lastUsedAt ? t('connections.lastUsed', { when: formatDate(token.lastUsedAt) }) : t('connections.neverUsed') }}</span>
            </span>
            <label class="flex shrink-0 cursor-pointer items-center gap-1.5 text-[12.5px] text-muted">
              <input type="checkbox" class="rounded-sm" :checked="!!token.notifyProposals" @change="setNotify(token.id, $event.target as HTMLInputElement)" />
              {{ t('connections.notify') }}
            </label>
            <button type="button" class="shrink-0 text-[12.5px]" :class="confirmingId === token.id ? 'text-warn' : 'text-accent hover:underline'" data-test="revoke" @click="revoke(token.id)">
              {{ confirmingId === token.id ? t('connections.confirmRevoke') : t('connections.revoke') }}
            </button>
          </div>
          <p v-if="token.kind === 'agent' && agentPinned" class="mt-2 text-[12.5px] text-muted" data-test="pinned">{{ t('connections.pinned') }}</p>
          <div v-else class="mt-3 grid gap-4 md:grid-cols-3">
            <fieldset v-for="g in groups" :key="g.id" :data-test="`group-${g.id}`">
              <legend class="text-[13px] font-semibold text-text">{{ t(`connections.groups.${g.id}`) }}</legend>
              <label v-for="c in g.items" :key="c.id" class="mt-1 flex cursor-pointer items-start gap-2 text-[13px] text-text">
                <input type="checkbox" class="mt-0.5 rounded-sm" :checked="token.allowed.includes(c.id)" :disabled="savingId === token.id" :value="c.id" @change="toggle(token, c.id, $event.target as HTMLInputElement)" />
                <span>
                  {{ c.title }}
                  <code class="block font-mono text-[11.5px] text-faint">{{ c.id }}</code>
                </span>
              </label>
            </fieldset>
          </div>
        </li>
      </ul>
      <p class="mt-3 text-[12.5px] text-faint">{{ t('connections.autosave') }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { formatMoment } from '@/lib/format'
import { MCP_CLIENTS, mcpSnippet, mcpUrl, type McpClientId } from '@/lib/mcpClients'
import { useDisplayTimeZone } from '@/composables/useDisplayTimeZone'
import { useFriendlyError } from '@/composables/useFriendlyError'
import type { AiStatus, ApiToken, CapabilityInfo, CreatedApiToken } from '@/api/types'

const { t, locale } = useI18n()
const { friendly } = useFriendlyError()
const { timeZone } = useDisplayTimeZone()

const tokens = ref<ApiToken[]>([])
const catalog = ref<CapabilityInfo[]>([])
const aiStatus = ref<AiStatus | null>(null)
const mcpEnabled = ref<boolean | null>(null)
const agentPinned = ref(false)
const loading = ref(true)
const error = ref('')
const client = ref<McpClientId>('claude-code')
const newName = ref('')
const creating = ref(false)
// The plaintext secret lives only here, until dismissed or the tab closes.
const created = ref<CreatedApiToken | null>(null)
const lastCreated = ref<{ id: number; name: string } | null>(null)
const copied = ref(false)
const testing = ref(false)
const testResult = ref<{ ok: boolean; name: string; when: string } | null>(null)
const confirmingId = ref<number | null>(null)
const savingId = ref<number | null>(null)

const assistantTokens = computed(() => tokens.value.filter((x) => x.kind !== 'api'))
const externalUsed = computed(() =>
  tokens.value
    .filter((x) => x.kind === 'mcp' && x.lastUsedAt)
    .sort((a, b) => b.lastUsedAt!.localeCompare(a.lastUsedAt!)),
)
// Event capabilities are for rules, not for what a token may call.
const callable = computed(() => catalog.value.filter((c) => c.kind !== 'event'))
const groups = computed(() => {
  const by = (f: (c: CapabilityInfo) => boolean) => callable.value.filter(f).sort((a, b) => a.title.localeCompare(b.title))
  return [
    { id: 'read' as const, items: by((c) => c.kind === 'read' && !c.sensitive) },
    { id: 'plan' as const, items: by((c) => c.kind === 'plan' && !c.sensitive) },
    { id: 'sensitive' as const, items: by((c) => c.sensitive) },
  ].filter((g) => g.items.length > 0)
})
const snippet = computed(() => (created.value ? mcpSnippet(client.value, mcpUrl(window.location.origin), created.value.token) : null))
const providerName = computed(() => ({ openai: 'OpenAI', claude: 'Claude', compatible: 'Ollama / own server' })[aiStatus.value?.provider ?? 'openai'])
const budgetPct = computed(() => {
  const s = aiStatus.value
  return s && s.dailyTokens > 0 ? Math.min(100, Math.round((s.usedToday / s.dailyTokens) * 100)) : 0
})

function formatDate(iso: string): string {
  return formatMoment(new Date(iso), 'dateTime', locale.value, timeZone.value)
}

async function loadTokens() {
  const tk = await api.tokens.list()
  tokens.value = tk.tokens
}

async function load() {
  loading.value = true
  try {
    const [, cat] = await Promise.all([loadTokens(), api.capabilities.list()])
    catalog.value = cat.capabilities
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    loading.value = false
  }
  // Both need settings.global; without it the tab still works, it just
  // cannot show the status or the endpoint warning.
  api.ai.status().then((s) => (aiStatus.value = s)).catch(() => {})
  api.settings.get().then((view) => {
    const fields = view.sections.flatMap((s) => s.fields)
    const enabled = fields.find((f) => f.key === 'mcp.enabled')
    if (enabled) mcpEnabled.value = enabled.value === true
    const pinned = fields.find((f) => f.key === 'ai.agent.allowed')
    agentPinned.value = !!pinned && typeof pinned.value === 'string' && pinned.value.trim() !== ''
  }).catch(() => {})
}

async function create() {
  const name = newName.value.trim()
  if (!name) return
  creating.value = true
  error.value = ''
  try {
    created.value = await api.tokens.create(name, 'mcp')
    lastCreated.value = { id: created.value.id, name: created.value.name }
    testResult.value = null
    newName.value = ''
    await loadTokens()
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    creating.value = false
  }
}

async function copy() {
  if (!snippet.value) return
  try {
    await navigator.clipboard.writeText(snippet.value.text)
    copied.value = true
  } catch {
    // Clipboard blocked (plain HTTP): the text is selectable on screen.
  }
}

function dismiss() {
  created.value = null
  copied.value = false
}

async function testConnection() {
  if (!lastCreated.value) return
  testing.value = true
  error.value = ''
  try {
    await loadTokens()
    const tk = tokens.value.find((x) => x.id === lastCreated.value!.id)
    testResult.value = tk?.lastUsedAt
      ? { ok: true, name: tk.name, when: formatDate(tk.lastUsedAt) }
      : { ok: false, name: lastCreated.value.name, when: '' }
  } catch (err) {
    error.value = friendly(err).text
  } finally {
    testing.value = false
  }
}

// One toggle = one save of the whole list, so it persists across reloads.
// Ids the catalog no longer knows are dropped, as before.
async function toggle(token: ApiToken, id: string, box: HTMLInputElement) {
  const on = box.checked
  const known = new Set(callable.value.map((c) => c.id))
  const next = new Set(token.allowed.filter((x) => known.has(x)))
  if (on) next.add(id)
  else next.delete(id)
  savingId.value = token.id
  error.value = ''
  try {
    await api.tokens.setAllowed(token.id, [...next])
    await loadTokens()
  } catch (err) {
    error.value = friendly(err).text
    // The list is unchanged, so Vue would not touch the box: put it back.
    box.checked = !on
    await loadTokens().catch(() => {})
  } finally {
    savingId.value = null
  }
}

async function setNotify(id: number, box: HTMLInputElement) {
  const on = box.checked
  error.value = ''
  try {
    await api.tokens.setNotifyProposals(id, on)
  } catch (err) {
    error.value = friendly(err).text
    box.checked = !on
  }
  await loadTokens().catch(() => {})
}

async function revoke(id: number) {
  if (confirmingId.value !== id) {
    confirmingId.value = id
    return
  }
  confirmingId.value = null
  try {
    await api.tokens.revoke(id)
    if (lastCreated.value?.id === id) {
      lastCreated.value = null
      created.value = null
      testResult.value = null
    }
    await loadTokens()
  } catch (err) {
    error.value = friendly(err).text
  }
}

onMounted(load)
</script>
