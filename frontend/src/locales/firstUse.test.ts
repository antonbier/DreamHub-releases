import { describe, expect, it } from 'vitest'
import de from './de.json'
import en from './en.json'
import it_ from './it.json'
import { EXAMPLES } from '@/lib/helpTopics'

// R3-8: the open S4 a newcomer meets on a first-use path. Each sentence that
// names a page, a button or a setting quotes its real label, so a rename
// cannot leave a hint pointing at nothing.
describe('first-use texts name real places', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: the main pages say what they are for (R3-1-06, R3-1-03)`, () => {
      for (const k of ['media', 'guide', 'channels'] as const) expect(m[k].intro, k).toBeTruthy()
      expect(m.channels.intro.toLowerCase()).toContain(m.channels.tabs.bouquets.replace(/s$/, '').toLowerCase())
    })
    it(`${name}: after a timer is made, it says where the recording goes (R3-2-03)`, () => {
      expect(m.guide.timerCreated).toContain(m.hub.media)
    })
    it(`${name}: no "data sources" jargon in the programme dialog (R3-2-04)`, () => {
      expect(m.discovery.noDetails).toContain(m.hub.guide)
      expect(m.discovery.noDetails).not.toMatch(/EPG/)
    })
    it(`${name}: the setup assistant explains Netcast and ZeroTier (R3-1-05)`, () => {
      expect(m.onboarding.cards.iptv.text).toMatch(/Netcast/)
      expect(m.onboarding.auth.subtitle).toMatch(/VPN/)
    })
    it(`${name}: Settings tabs say what they hold (R3-5-03)`, () => {
      for (const k of ['general', 'access', 'system'] as const) expect(m.settings.tabIntro[k], k).toBeTruthy()
      expect(m.settings.tabIntro.access).toContain(m.settings.auth.enabled)
    })
    it(`${name}: the empty Inbox says where proposals come from (R3-4-03)`, () => {
      expect(m.proposals.empty).toContain(m.discovery.tabs.assistant)
      expect(m.proposals.empty).toContain(m.automation.stage.propose)
    })
    it(`${name}: simple Films without Plex points to the setting (R3-2-08)`, () => {
      expect(m.easy.films.notSetUp).toContain(`${m.settings.page.title} → ${m.settings.group.media.title}`)
    })
    it(`${name}: the help's search example searches what its button says (R3-6-03)`, () => {
      const q = m.help.examples.searchText
      expect(m.help.examples.search).toContain(q)
      const to = EXAMPLES.home[0].to((k) => k.split('.').reduce<any>((o, x) => o[x], m)) as { query: { q: string } }
      expect(to.query.q).toBe(q)
    })
  }
})

describe('the first-steps card names the guide (R3-1-02)', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(name, () => {
      const text = m.firstSteps.items.record.text
      for (const label of [m.hub.guide, m.guide.record, m.hub.timer, m.hub.media]) expect(text).toContain(label)
    })
  }
})

// After R3-9: one name for the feeds sheet, "feed" explained and not used
// for package sources, one name for the AI Center's Connections tab, and
// MCP said in words (R3-3-03, R3-4-03).
describe('one word for one thing', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: the feeds sheet has one name wherever it is opened or named (R3-3-03)`, () => {
      expect(m.feeds.open.startsWith(m.feeds.title)).toBe(true)
      expect(m.dashboard.tile.feeds).toBe(m.feeds.title)
      expect(m.tour.stream.adds).toContain(m.feeds.title)
      expect(m.problem.channels.bouquetInFeed).toContain(m.feeds.title)
    })
    it(`${name}: the sheet says what a feed is; package sources are not feeds (R3-3-03)`, () => {
      expect(m.feeds.intro).toMatch(/Kodi/)
      for (const s of [m.problem.selfupdate.fromGitHub, m.apps.docker.step.overlay.feed, m.apps.docker.step.overlay.official, m.admin.packages.feedName]) {
        expect(s).not.toMatch(/feed/i)
      }
    })
    it(`${name}: the Connections tab is named the same where it is pointed to (R3-4-03)`, () => {
      expect(m.onboarding.ai.uses.outside.text).toContain(m.discovery.tabs.connect)
      expect(m.ask.can.extensions).toContain(m.discovery.tabs.connect)
    })
    it(`${name}: MCP is said in words and the switch is named by its label (R3-4-03)`, () => {
      expect(m.connections.external.where).toMatch(/MCP, \S/)
      expect(m.connections.wizard.endpointOff).toContain('{allow}')
      expect(m.connections.wizard.endpointOff).toContain('{section}')
      expect(m.connections.wizard.endpointOff).not.toMatch(/endpoint/i)
    })
  }
})

// R3-4-02 and R3-5-02, after R3-9.
describe('apps and updates', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: the container tab is not called like its page, and the lead names every tab (R3-4-02)`, () => {
      expect(m.apps.tabs.docker).not.toBe(m.hub.apps)
      for (const k of ['packages', 'extensions', 'docker']) expect(m.apps.lead).toContain(`{${k}}`)
      expect(m.apps.leadNoDocker).not.toContain('{docker}')
      expect(m.apps.intro.docker).not.toMatch(/beta/i)
    })
    it(`${name}: the update previews say to back up first (R3-5-02)`, () => {
      expect(m.updates.backupFirst).toContain('{where}')
    })
  }
})

// R3-2-05/06 and R3-3-04/05, after R3-9.
describe('the TV, Live TV and IPTV say what they do', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: switching in the guide says it is the box's TV (R3-2-05)`, () => {
      for (const s of [m.guide.switch, m.guide.switchNow, m.guide.switchedNow]) expect(s).toMatch(/TV|Fernseher/)
    })
    it(`${name}: the Live TV button says it plays the TV's channel here (R3-2-06)`, () => {
      expect(m.stream.watchTv).toMatch(/browser/i)
    })
    it(`${name}: the IPTV page says what IPTV and Netcast are, where a source's actions are, and what other players use (R3-3-04/05)`, () => {
      expect(m.iptv.intro).toMatch(/Netcast/)
      for (const k of ['programme', 'settings', 'refresh']) expect(m.iptv.menuHint).toContain(`{${k}}`)
      expect(m.iptv.otherPlayers).toMatch(/[“„«]\{feeds\}[”“»]/) // the feed's name is quoted: it is a label on another page (R4-5-02)
    })
    it(`${name}: the Plex fallback step names the real option and its place, without a hedge (R3-3-04)`, () => {
      const step = m.feeds.trouble.port // the fallback moved under "Not working?"
      expect(step).toContain(m.feeds.tunerPort)
      expect(step).toContain(m.feeds.more.split(':')[0])
      expect(step).not.toMatch(/not tried|nicht ausprobiert|non ancora provato/)
    })
  }
})

// R3-4-04, after R3-9: the automation form's help and refusals use its own
// headings, not the rule format's words.
describe('automations speak the form\'s words', () => {
  const words: Record<string, RegExp> = { en: /\b(stage|trigger|plan)\b/i, de: /\b(Stufe|Auslöser|Plan)\b/, it: /\b(livello|avvio|piano)\b/i }
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: no stage, trigger or plan in the help a newcomer reads`, () => {
      for (const s of [m.automation.stageHelp.runSaveFirst, m.automation.envelope.nothingElse, m.automation.wizard.help.when]) expect(s).not.toMatch(words[name])
      expect(Object.keys(m.automation.issue).sort()).toEqual(['condition', 'step'])
    })
  }
})

// R3-2-03, after R3-9: a conflict says with what, and what to do.
describe('a tuner conflict says what to do', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: the Timers hint quotes the row's label and names the TV guide; the preview names the other timers`, () => {
      expect(m.timers.conflictHint).toContain('{label}')
      expect(m.timers.conflictHint).toContain('{guide}')
      expect(m.timers.likelyConflictWith.startsWith(m.timers.likelyConflict)).toBe(true)
      expect(m.problem.timer.conflict).toContain('{with}')
      expect(m.problem.timer.conflict).toContain(m.hub.guide)
    })
  }
})

// Second Live TV pass (2026-11-21): a film that cannot start on the TV says why
// and where it is switched on, instead of "try again in a moment".
describe('the library says why a film does not start on the box', () => {
  for (const [name, m] of [['en', en], ['de', de], ['it', it_]] as const) {
    it(`${name}: library_play_unavailable names the server's switch`, () => {
      const msg = m.error.plan.library_play_unavailable
      expect(msg).toContain(m.settings.libraryServers.form.playOnBox)
    })
  }
})
