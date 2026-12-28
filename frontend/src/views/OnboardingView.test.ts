import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import OnboardingView from './OnboardingView.vue'
import { ApiError } from '@/api/client'
import { useNavigationStore } from '@/stores/navigation'
import { useHelp } from '@/composables/useHelp'
import type { Navigation } from '@/api/types'

const push = vi.fn()
let updateFails = false
const update = vi.fn(async () => {
  if (updateFails) throw new Error('offline')
  return {}
})
let admin = true
let authOn = false // what the box says about the sign-in when the wizard asks
let askFails = false // the box does not answer the question
let askGate: Promise<void> | null = null // holds the answer back (a slow box)
const settingsView = () => ({
  sections: [
    {
      id: 'auth',
      label: 'Sign-in',
      tab: 'access',
      fields: [
        { key: 'auth.enabled', type: 'bool', scope: 'global', label: 'x', default: false, value: authOn, hasValue: authOn, isDefault: !authOn },
        { key: 'auth.username', type: 'string', scope: 'global', label: 'x', default: '', value: authOn ? 'family' : '', hasValue: authOn, isDefault: !authOn },
      ],
    },
  ],
})

vi.mock('vue-router', () => ({ useRouter: () => ({ push }), useRoute: () => ({ path: '/onboarding', query: {} }) }))
const login = vi.fn(async (..._a: unknown[]) => ({ ok: true }))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => admin, login: (...a: unknown[]) => login(...a) }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    deviceInfo: async () => ({ deviceName: 'Dreambox One', imageVersion: '5.0', enigmaVersion: '5.0', frontends: [{ model: 'DVB-S2' }] }),
    settings: { update: (...a: unknown[]) => update(...(a as [])), get: async () => {
      if (askGate) await askGate
      if (askFails) throw new Error('offline')
      return settingsView()
    } },
  },
}))
vi.mock('@/lib/clock', () => ({ clockSkewMinutes: async () => 0 }))
vi.mock('qrcode', () => ({ default: { toDataURL: async () => 'data:image/png;base64,' } }))
vi.mock('@/components/settings/BoxesPanel.vue', () => ({ default: { template: '<div data-test="boxes-panel" />' } }))

const nav = (items: { path: string; status?: 'available' | 'degraded' | 'unavailable'; notConfigured?: boolean }[]): Navigation => ({
  labels: 'descriptive',
  sections: [
    {
      id: 's',
      items: items.map((i) => ({ id: i.path, kind: 'hub' as const, label: i.path, icon: 'x', path: i.path, status: i.status ?? 'available', problems: i.notConfigured ? [{ code: 'connector.notConfigured' } as never] : [] })),
    },
  ],
})

async function mountWizard(n: Navigation | null = nav([{ path: '/media' }, { path: '/library' }, { path: '/iptv', status: 'degraded' }])) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useNavigationStore().navigation = n
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(OnboardingView, { global: { plugins: [i18n, pinia], stubs: { Icon: true, RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  await flushPromises()
  return w
}
const click = async (w: Awaited<ReturnType<typeof mountWizard>>, text: string) => {
  await w.findAll('button').find((b) => b.text() === text)!.trigger('click')
  await flushPromises()
}

describe('Setup assistant', () => {
  beforeEach(() => {
    push.mockClear()
    update.mockClear()
    admin = true
    authOn = false
    login.mockClear()
    askFails = false
    askGate = null
    updateFails = false
    useHelp().close()
  })

  it('starts with what DreamHub can do, each task with its state on this box', async () => {
    const w = await mountWizard()
    expect(w.find('h1').text()).toBe('Welcome to DreamHub')
    const states = Object.fromEntries(w.findAll('li[class*="border"]').map((li) => [li.find('p').text(), li.find('[data-state]').exists() ? li.find('[data-state]').attributes('data-state') : null]))
    expect(states['Recordings and timers']).toBe('ready')
    expect(states['Library (optional)']).toBe('ready')
    expect(states['Internet channels']).toBe('problem')
    expect(states['Series']).toBe('ready') // lives in the library page since the Series menu item was retired (V3)
    expect(states['For the whole household']).toBeNull() // a task without a page of its own has no state
  })

  it('says nothing about state while the menu has not been loaded', async () => {
    const w = await mountWizard(null)
    expect(w.findAll('[data-state]').every((e) => e.attributes('data-state') === 'absent')).toBe(true)
  })

  it('goes on to the box, which can take more boxes, then access, AI and the end', async () => {
    const w = await mountWizard()
    await click(w, 'Next')
    expect(w.find('h1').text()).toBe('Your Dreambox')
    expect(w.find('[data-test="boxes-panel"]').exists()).toBe(true)
    await click(w, 'Next')
    expect(w.find('h1').text()).toBe('Sign-in')
    expect(w.text()).toContain('Everyone in your household can have their own profile')
    await click(w, 'Next')
    // Only told of: the set-up itself is in Settings → General.
    expect(w.find('h1').text()).toBe('A secure connection')
    expect(w.text()).toContain('Until then, nothing changes')
    expect(w.find('a[href="/settings/general#secure"]').exists()).toBe(true)
    await click(w, 'Next')
    expect(w.find('h1').text()).toBe('AI in DreamHub')
    expect(w.text()).toContain('An assistant only proposes')
    await click(w, 'Later')
    expect(w.find('h1').text()).toBe('All set')
  })

  // Found at rc5: the wizard always started with the sign-in off and wrote "off" on Next, so going through it again
  // on a box that had a sign-in switched it off without a word.
  describe('the sign-in step on a box that already has a sign-in', () => {
    const toSignIn = async () => {
      const w = await mountWizard()
      await click(w, 'Next')
      await click(w, 'Next')
      expect(w.find('h1').text()).toBe('Sign-in')
      return w
    }
    const switchEl = (w: Awaited<ReturnType<typeof mountWizard>>) => w.find('button[role="switch"]')

    it('shows it as on, with the user name, and Next leaves it alone', async () => {
      authOn = true
      const w = await toSignIn()
      expect(switchEl(w).attributes('aria-checked')).toBe('true')
      expect((w.find('input[autocomplete="username"]').element as HTMLInputElement).value).toBe('family')
      expect(w.text()).toContain('already on')
      await click(w, 'Next')
      expect(update).not.toHaveBeenCalled()
      expect(w.find('h1').text()).toBe('A secure connection')
    })

    it('switches it off only when the person does', async () => {
      authOn = true
      const w = await toSignIn()
      await switchEl(w).trigger('click')
      await click(w, 'Next')
      expect(update).toHaveBeenCalledWith({ 'auth.enabled': false })
    })

    it('a new password with the sign-in on writes it with the shown user name', async () => {
      authOn = true
      const w = await toSignIn()
      await w.find('input[autocomplete="new-password"]').setValue('a-new-password')
      await click(w, 'Next')
      expect(update).toHaveBeenCalledWith({ 'auth.enabled': true, 'auth.username': 'family', 'auth.password': 'a-new-password' })
      expect(login).toHaveBeenCalledWith('family', 'a-new-password') // signed in with what was saved
      expect(w.find('h1').text()).toBe('A secure connection') // and the wizard goes on
    })

    it('the switch and the fields are locked while it is saved', async () => {
      authOn = true
      let release!: () => void
      update.mockImplementationOnce(() => new Promise((r) => (release = () => r({}))) as never)
      const w = await toSignIn()
      await w.find('input[autocomplete="new-password"]').setValue('a-new-password')
      await click(w, 'Next') // the save is pending
      expect(switchEl(w).attributes('disabled')).toBeDefined()
      expect(w.find('input[autocomplete="new-password"]').attributes('disabled')).toBeDefined()
      expect(w.find('input[autocomplete="username"]').attributes('disabled')).toBeDefined()
      release()
      await flushPromises()
      expect(login).toHaveBeenCalledWith('family', 'a-new-password')
    })

    it('a late answer does not overwrite what the person already typed, nor switch off what they never saw', async () => {
      authOn = true
      let open!: () => void
      askGate = new Promise<void>((r) => (open = r))
      const w = await toSignIn() // the answer is still pending
      await switchEl(w).trigger('click') // on
      await w.find('input[autocomplete="username"]').setValue('someone-else')
      await w.find('input[autocomplete="new-password"]').setValue('a-new-password')
      open()
      await flushPromises() // the late answer arrives now
      expect((w.find('input[autocomplete="username"]').element as HTMLInputElement).value).toBe('someone-else')
      await click(w, 'Next')
      expect(update).toHaveBeenCalledWith({ 'auth.enabled': true, 'auth.username': 'someone-else', 'auth.password': 'a-new-password' })
    })

    it('toggled on and off again before the answer, Next writes nothing (the answer is ignored)', async () => {
      authOn = true
      let open!: () => void
      askGate = new Promise<void>((r) => (open = r))
      const w = await toSignIn()
      await switchEl(w).trigger('click')
      await switchEl(w).trigger('click')
      open()
      await flushPromises()
      await click(w, 'Next')
      expect(update).not.toHaveBeenCalled()
    })

    it('switching it off that fails is said and the step stays', async () => {
      authOn = true
      updateFails = true
      const w = await toSignIn()
      await switchEl(w).trigger('click')
      await click(w, 'Next')
      expect(w.find('h1').text()).toBe('Sign-in')
      expect(w.text()).toContain('could not be changed')
      updateFails = false
      await click(w, 'Next') // retried
      expect(w.find('h1').text()).toBe('A secure connection')
    })

    it('after a failed switch-off the step goes on from what the box says, so a switch-off that was saved anyway is not skipped', async () => {
      authOn = true
      updateFails = true
      const w = await toSignIn()
      await switchEl(w).trigger('click') // off
      authOn = false // the box saved it although the answer was an error
      await click(w, 'Next')
      expect(w.text()).toContain('could not be changed')
      expect(switchEl(w).attributes('aria-checked')).toBe('false') // shown as the box has it now
      await switchEl(w).trigger('click') // on again, no password
      await click(w, 'Next')
      expect(w.find('h1').text()).toBe('Sign-in') // nothing is skipped: a password is needed
    })

    it('a failed switch-off and a box that then cannot be asked: Next asks again and stays until it can', async () => {
      authOn = true
      updateFails = true
      const w = await toSignIn()
      await switchEl(w).trigger('click')
      askFails = true // the reload after the failure fails too
      await click(w, 'Next')
      updateFails = false
      await click(w, 'Next') // still cannot be asked: nothing is skipped
      expect(w.find('h1').text()).toBe('Sign-in')
      askFails = false
      await click(w, 'Next') // asked now: the box has the sign-in on, the switch is off, so the switch-off is retried
      expect(w.find('h1').text()).toBe('A secure connection')
    })

    it('enabling that failed twice (the save, then the question) is retried when the box answers, not dropped', async () => {
      const w = await toSignIn() // no sign-in on the box
      await switchEl(w).trigger('click') // on
      await w.find('input[autocomplete="username"]').setValue('rowan')
      await w.find('input[autocomplete="new-password"]').setValue('a-long-password')
      updateFails = true
      askFails = true
      await click(w, 'Next')
      updateFails = false
      askFails = false
      await click(w, 'Next') // asked again, the switch is still on: the sign-in is written now
      expect(update).toHaveBeenLastCalledWith({ 'auth.enabled': true, 'auth.username': 'rowan', 'auth.password': 'a-long-password' })
      expect(w.find('h1').text()).toBe('A secure connection')
    })

    it('the step is locked while a save is pending, and what was typed stays after an uncertain failure', async () => {
      authOn = true
      let release!: () => void
      update.mockImplementationOnce(() => new Promise((_r, rej) => (release = () => rej(new Error('lost')))) as never)
      const w = await toSignIn()
      await w.find('input[autocomplete="username"]').setValue('renamed')
      await w.find('input[autocomplete="new-password"]').setValue('a-new-password')
      await click(w, 'Next')
      expect(w.find('button[disabled]').exists()).toBe(true) // the button is locked while the first save is out
      expect(update).toHaveBeenCalledTimes(1)
      release()
      await flushPromises()
      expect((w.find('input[autocomplete="username"]').element as HTMLInputElement).value).toBe('renamed')
    })

    it('enabling that failed while the box can be asked again keeps the switch on and retries on the next Next', async () => {
      const w = await toSignIn() // no sign-in on the box
      await switchEl(w).trigger('click')
      await w.find('input[autocomplete="username"]').setValue('rowan')
      await w.find('input[autocomplete="new-password"]').setValue('a-long-password')
      updateFails = true
      await click(w, 'Next') // fails; the box (asked again) still has no sign-in
      expect(switchEl(w).attributes('aria-checked')).toBe('true') // the person's choice stays
      updateFails = false
      await click(w, 'Next')
      expect(update).toHaveBeenLastCalledWith({ 'auth.enabled': true, 'auth.username': 'rowan', 'auth.password': 'a-long-password' })
      expect(w.find('h1').text()).toBe('A secure connection')
    })

    it('a failed switch-off keeps an edited user name when it is switched on again', async () => {
      authOn = true
      updateFails = true
      const w = await toSignIn()
      await w.find('input[autocomplete="username"]').setValue('renamed')
      await switchEl(w).trigger('click') // off
      await click(w, 'Next') // fails, reload succeeds
      await switchEl(w).trigger('click') // on again
      expect((w.find('input[autocomplete="username"]').element as HTMLInputElement).value).toBe('renamed')
    })

    it('a refused value keeps what was typed (nothing was saved), it does not reload the old user name', async () => {
      authOn = true
      const w = await toSignIn()
      await w.find('input[autocomplete="username"]').setValue('renamed')
      await w.find('input[autocomplete="new-password"]').setValue('short')
      update.mockImplementationOnce(async () => {
        throw Object.assign(new (ApiError as unknown as new () => Error)(), { details: { 'auth.password': { code: 'too_short' } } })
      })
      await click(w, 'Next')
      expect((w.find('input[autocomplete="username"]').element as HTMLInputElement).value).toBe('renamed')
    })

    it('Back is locked while the save is pending', async () => {
      authOn = true
      let release!: () => void
      update.mockImplementationOnce(() => new Promise((r) => (release = () => r({}))) as never)
      const w = await toSignIn()
      await w.find('input[autocomplete="new-password"]').setValue('a-new-password')
      await click(w, 'Next')
      const back = w.findAll('button').find((b) => b.text() === 'Back')!
      expect(back.attributes('disabled')).toBeDefined()
      release()
      await flushPromises()
    })

    it('a changed user name without a new password is said, not dropped', async () => {
      authOn = true
      const w = await toSignIn()
      await w.find('input[autocomplete="username"]').setValue('renamed')
      await click(w, 'Next')
      expect(update).not.toHaveBeenCalled()
      expect(w.find('h1').text()).toBe('Sign-in')
      expect(w.text()).toContain('new password')
    })

    it('a slow box: Next before the answer arrives writes nothing, and the late answer changes nothing on the next page', async () => {
      authOn = true
      let open!: () => void
      askGate = new Promise<void>((r) => (open = r))
      const w = await mountWizard()
      await click(w, 'Next')
      await click(w, 'Next')
      await click(w, 'Next') // before the answer
      expect(update).not.toHaveBeenCalled()
      open()
      await flushPromises()
      expect(update).not.toHaveBeenCalled()
    })

    it('writes nothing for a box without a sign-in that stays without', async () => {
      const w = await toSignIn()
      expect(switchEl(w).attributes('aria-checked')).toBe('false')
      await click(w, 'Next')
      expect(update).not.toHaveBeenCalled()
    })

    it('never switches it off when the box could not be asked', async () => {
      authOn = true
      askFails = true
      const w = await mountWizard()
      await click(w, 'Next')
      await click(w, 'Next')
      await click(w, 'Next')
      expect(update).not.toHaveBeenCalledWith({ 'auth.enabled': false })
    })
  })

  it('keeps the boxes panel from people who may not change settings', async () => {
    admin = false
    const w = await mountWizard()
    await click(w, 'Next')
    expect(w.find('[data-test="boxes-panel"]').exists()).toBe(false)
  })

  it('opens the guide from the first page and from the last', async () => {
    const w = await mountWizard()
    await click(w, 'Read the user guide')
    expect(useHelp().isOpen.value).toBe(true)
    expect(useHelp().request.value).toBe('whats-where')
    useHelp().close()
    for (const _ of [1, 2, 3, 4, 5]) await w.findAll('button').find((b) => b.text() === 'Next' || b.text() === 'Later')!.trigger('click')
    await click(w, 'Open the guide now')
    expect(useHelp().request.value).toBe('first-steps')
  })

  it('finishes by remembering on the box that it ran, and goes to the start page', async () => {
    const w = await mountWizard()
    for (const _ of [1, 2, 3, 4, 5]) await w.findAll('button').find((b) => b.text() === 'Next' || b.text() === 'Later')!.trigger('click')
    await click(w, 'Finish')
    expect(update).toHaveBeenCalledWith({ 'general.setupDone': true })
    expect(push).toHaveBeenCalledWith('/')
  })

  it('leaves for Settings → AI from the AI page, counting the assistant as done', async () => {
    const w = await mountWizard()
    for (const _ of [1, 2, 3, 4]) await w.findAll('button').find((b) => b.text() === 'Next')!.trigger('click')
    await click(w, 'Set up AI in Settings')
    expect(update).toHaveBeenCalledWith({ 'general.setupDone': true })
    expect(push).toHaveBeenCalledWith('/settings/ai')
  })
})
