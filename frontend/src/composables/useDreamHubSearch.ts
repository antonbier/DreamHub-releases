// DreamHub as a source of the search (docs/archive/PLAN_SEARCH_UX.md, S2, D2 and D7):
// pages and menu items (with the words they are also found by), settings with
// their path, help topics, installed apps and extensions. Each part answers
// only what the profile may see; a part that cannot be loaded is left out.
// The popup uses it today, the full page (S3) will.
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/api/client'
import { useAuth } from '@/composables/useAuth'
import { useHubLabel } from '@/composables/useHubLabel'
import { useSettingsText } from '@/composables/useSettingsText'
import { groupOfSection } from '@/lib/settingsTabs'
import { useNavigationStore } from '@/stores/navigation'
import { fold } from '@/lib/searchAreas'
import { helpHits, matchesAll } from '@/lib/dreamhubSearch'
import type { ExtensionCard, HelpGuide, InstalledApp, SettingSection } from '@/api/types'

export type DreamHubKind = 'page' | 'setting' | 'help' | 'app'

export interface DreamHubHit {
  key: string
  kind: DreamHubKind
  label: string
  /** The path to the hit: "Settings › Library › Jellyseerr". */
  subtitle?: string
  icon: string
  /** A page to go to; a help topic has none (it opens the Help panel). */
  path?: string
  helpId?: string
  /** The label is exactly what was typed (the Best hit). */
  exact: boolean
}

const GROUP_SEPARATOR = ' › '

export function useDreamHubSearch() {
  const { t, te, locale } = useI18n()
  const { can, container } = useAuth()
  const { hubLabel } = useHubLabel()
  const navigation = useNavigationStore()
  const settingsText = useSettingsText()

  const sections = ref<SettingSection[]>([])
  const guide = ref<HelpGuide | null>(null)
  const apps = ref<InstalledApp[]>([])
  const extensions = ref<ExtensionCard[]>([])

  /** Loads what the parts run over; call once per opening of the search. */
  async function load() {
    const quiet = async <T>(run: () => Promise<T>, fallback: T): Promise<T> => {
      try {
        return await run()
      } catch {
        return fallback
      }
    }
    const [s, g, a, e] = await Promise.all([
      quiet(async () => (await api.settings.get()).sections, [] as SettingSection[]),
      guide.value?.lang === locale.value.slice(0, 2) ? Promise.resolve(guide.value) : quiet(() => api.help(locale.value), null as HelpGuide | null),
      can('system') ? quiet(async () => (await api.apps.installed()).apps ?? [], [] as InstalledApp[]) : Promise.resolve([] as InstalledApp[]),
      quiet(async () => (await api.extensions.list()).extensions ?? [], [] as ExtensionCard[]),
    ])
    sections.value = s
    guide.value = g
    apps.value = a
    extensions.value = e
  }

  const pages = computed(() =>
    (navigation.navigation?.sections.flatMap((s) => s.items) ?? [])
      // The Apps page is for admins (as in the sidebar): no way to it for others.
      .filter((i) => i.id !== 'apps' || can('system'))
      .map((i) => {
        const label = hubLabel(i)
        const kw = `search.keywords.${i.id}`
        return { id: i.id, path: i.path, icon: i.icon, label, keywords: te(kw) ? t(kw) : '' }
      }),
  )

  /** Page and setting titles the "did you mean" may compare against. */
  const terms = computed(() => [...pages.value.map((p) => p.label), ...sections.value.map((s) => settingsText.sectionTitle(s))])

  function search(q: string): DreamHubHit[] {
    const query = q.trim()
    if (query === '') return []
    const f = fold(query)
    const out: DreamHubHit[] = []

    for (const p of pages.value) {
      const byName = matchesAll(p.label, query)
      if (!byName && !matchesAll(p.keywords, query)) continue
      out.push({ key: `page:${p.path}`, kind: 'page', label: p.label, subtitle: byName ? undefined : t('search.alsoCalled', { words: p.keywords.split(/\s+/).filter((w) => matchesAll(w, query)).join(', ') }), icon: p.icon, path: p.path, exact: fold(p.label) === f })
    }

    if (f.length >= 2) {
      const root = t('search.path.settings')
      for (const sec of sections.value) {
        // A section with only hidden fields is not on the settings page either (SettingsView, tabSections).
        const fields = sec.fields.filter((x) => !x.hidden)
        if (fields.length === 0) continue
        const title = settingsText.sectionTitle(sec)
        // Where the section sits on the page (src/lib/settingsTabs.ts).
        const tab = groupOfSection(sec)
        const trail = [root, t(`settings.group.${tab}.title`), title]
        if (matchesAll(title, query)) {
          out.push({ key: `setting:${sec.id}`, kind: 'setting', label: title, subtitle: trail.slice(0, 2).join(GROUP_SEPARATOR), icon: 'settings', path: `/settings/${tab}#${sec.id}`, exact: false })
          continue
        }
        // A field: the path ends at its section and the link opens at the field.
        for (const field of fields) {
          const label = settingsText.fieldLabel(field)
          if (!matchesAll(label, query)) continue
          out.push({ key: `setting:${field.key}`, kind: 'setting', label, subtitle: trail.join(GROUP_SEPARATOR), icon: 'settings', path: `/settings/${tab}#setting-${field.key}`, exact: false })
        }
      }
    }

    for (const h of helpHits(guide.value, query)) {
      out.push({ key: `help:${h.id}`, kind: 'help', label: h.title, subtitle: `${t('search.path.help')}${GROUP_SEPARATOR}${h.chapter}`, icon: 'help', helpId: h.id, exact: false })
    }

    for (const a of apps.value) {
      if (!matchesAll(a.name, query)) continue
      out.push({ key: `app:${a.id}`, kind: 'app', label: a.name, subtitle: `${t('search.path.apps')}${GROUP_SEPARATOR}${t('apps.tabs.docker')}`, icon: 'extension', path: container.value ? '/apps' : '/apps?tab=docker', exact: false })
    }
    for (const e of extensions.value) {
      if (e.admin && !can('system')) continue
      if (!matchesAll(e.name, query)) continue
      out.push({ key: `app:ext:${e.id}`, kind: 'app', label: e.name, subtitle: `${t('search.path.apps')}${GROUP_SEPARATOR}${t('apps.tabs.extensions')}`, icon: e.icon || 'extension', path: '/apps?tab=extensions', exact: false })
    }
    return out
  }

  return { load, search, terms }
}
