// Translates status.Problem values from the backend (internal/status,
// "Code and Fix are i18n keys... never finished text") into UI strings.
// `problem.<code>` and `fix.<fix>` are namespaced the same way the backend
// codes are (dots become nested JSON keys in the locale files).
import { useI18n } from 'vue-i18n'
import type { Problem } from '@/api/types'
import { useHubLabel } from './useHubLabel'

// `te()` checks the active locale only, not the English fallback, so a
// problem/fix code missing from say Italian would wrongly report "doesn't
// exist" even though it resolves fine. Comparing the translated result to
// the key itself (vue-i18n's behavior for a truly missing message) sidesteps
// that and matches the fallback chain the UI actually uses.
function translateOrRaw(t: (key: string, params: Record<string, unknown>) => string, key: string, raw: string, params: Record<string, unknown>) {
  const result = t(key, params)
  return result === key ? raw : result
}

export function useProblem() {
  const { t, te, locale } = useI18n()
  const { hubName } = useHubLabel()

  // The backend names hubs by id ("timer", or "media, timer"); the screen
  // says what they are called there ("Timers").
  function withHubNames(params: Record<string, unknown> | undefined): Record<string, unknown> {
    const out = { ...(params ?? {}) }
    if (typeof out.hub === 'string') out.hub = hubName(out.hub)
    // A settings section id ("tmdb") as the section's title on screen.
    if (typeof out.section === 'string' && te(`settings.${out.section}.title`)) out.section = t(`settings.${out.section}.title`)
    if (typeof out.hubs === 'string') out.hubs = out.hubs.split(', ').map(hubName).join(', ')
    // Setting keys a restore kept or left out ("push.topic") as what they are
    // called on screen, joined the locale's way.
    if (Array.isArray(out.settings)) {
      const names = out.settings.map((k) => (typeof k === 'string' && te(`problem.backup.setting.${k}`) ? t(`problem.backup.setting.${k}`) : String(k)))
      out.settings = new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)
    }
    // A timer conflict's other timers ({name, serviceName}) as "Tatort (Das
    // Erste HD) and Heat (arte)" (R3-2-03).
    if (Array.isArray(out.with)) {
      const names = out.with.map((w) => (w && typeof w === 'object' && 'name' in w ? `${(w as { name: string }).name} (${(w as { serviceName?: string }).serviceName ?? ''})`.replace(' ()', '') : String(w)))
      out.with = new Intl.ListFormat(locale.value, { type: 'conjunction' }).format(names)
    }
    return out
  }

  // problem.Code is unprefixed (e.g. "connector.notConfigured" — status.go)
  // and lives under the "problem" locale namespace here.
  // The optional film database being off is not an error the household
  // needs the technical wording for.
  const isTmdbOff = (p: Problem) => p.code === 'connector.notConfigured' && p.params?.connector === 'TMDB'

  // The AI provider is named after what the box found first (OpenAI) even when
  // the person has chosen nothing: say "no AI provider", not a brand.
  const isAiOff = (p: Problem) => p.code === 'connector.notConfigured' && p.params?.connector === 'OpenAI'

  function describe(problem: Problem): string {
    if (isTmdbOff(problem)) return t('problem.tmdbOff')
    if (isAiOff(problem)) return t('problem.aiOff')
    return translateOrRaw(t, `problem.${problem.code}`, problem.code, withHubNames(problem.params))
  }

  // problem.Fix, unlike Code, already carries its own "fix." prefix in the
  // backend (status.go: FixConfigureInSettings = "fix.configureInSettings"),
  // so it's used as the locale key directly, not prefixed again.
  function describeFix(problem: Problem): string | undefined {
    if (!problem.fix || isTmdbOff(problem)) return undefined
    return translateOrRaw(t, problem.fix, problem.fix, withHubNames(problem.fixParams))
  }

  return { describe, describeFix }
}
