import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import PairView from './PairView.vue'

const claim = vi.fn()
const session = vi.fn()
const setProfileToken = vi.fn()

vi.mock('@/api/client', () => ({
  ApiError: class ApiError extends Error {
    constructor(
      public status: number,
      public code: string,
    ) {
      super(code)
    }
  },
  api: { tvPair: { claim: (...a: unknown[]) => claim(...a), session: (...a: unknown[]) => session(...a) } },
}))
vi.mock('@/api/authState', () => ({ setProfileToken: (t: string | null) => setProfileToken(t) }))
vi.mock('@/lib/box', () => ({ routerBase: '' }))

async function mountPage(hash = '') {
  window.history.replaceState(null, '', '/pair' + hash)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(PairView, { global: { plugins: [i18n] } })
  await flushPromises()
  return w
}
const tick = async (ms = 2000) => {
  await vi.advanceTimersByTimeAsync(ms)
  await flushPromises()
}
const err = async (status: number, code: string) => new (await import('@/api/client')).ApiError(status, code, '')

beforeEach(() => {
  vi.useFakeTimers()
  claim.mockReset()
  session.mockReset()
  setProfileToken.mockReset()
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('PairView', () => {
  it('takes the code from the address fragment, sends it at once and clears the address bar', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValue({ state: 'pending' })
    const w = await mountPage('#code=ABCDEFGH')
    expect(claim).toHaveBeenCalledWith('ABCDEFGH', undefined)
    expect(window.location.hash).toBe('')
    expect(w.find('[data-test="waiting"]').exists()).toBe(true)
  })

  it('takes a typed code with its dash and shows nothing sent before the button', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValue({ state: 'pending' })
    const w = await mountPage()
    expect(claim).not.toHaveBeenCalled()
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeDefined()
    await w.find('[data-test="code"]').setValue('abcd-efgh')
    await w.find('[data-test="name"]').setValue(' Anna ')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(claim).toHaveBeenCalledWith('ABCDEFGH', 'Anna')
  })

  it('waits for the TV, then stores the profile token once and leaves', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValueOnce({ state: 'pending' }).mockResolvedValueOnce({ state: 'confirmed', pin: false, token: 'tok', profile: { id: 1, name: 'Living room', role: 'viewer' } })
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, hash: '#code=ABCDEFGH', pathname: '/pair', search: '', assign })
    const w = await mountPage('#code=ABCDEFGH')
    expect(setProfileToken).not.toHaveBeenCalled()
    await tick()
    expect(setProfileToken).not.toHaveBeenCalled()
    await tick()
    expect(setProfileToken).toHaveBeenCalledWith('tok')
    expect(w.find('[data-test="done"]').text()).toContain('Living room')
    await tick(1500)
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('asks for the PIN of a profile with one and sends it', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValueOnce({ state: 'confirmed', pin: true }).mockResolvedValueOnce({ state: 'confirmed', pin: false, token: 'tok', profile: { id: 1, name: 'Me', role: 'admin' } })
    const w = await mountPage('#code=ABCDEFGH')
    await tick()
    expect(w.find('[data-test="pin"]').exists()).toBe(true)
    expect(setProfileToken).not.toHaveBeenCalled()
    await w.find('[data-test="pin"]').setValue('1234')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(session).toHaveBeenLastCalledWith('r1', 's1', '1234')
    expect(setProfileToken).toHaveBeenCalledWith('tok')
  })

  it('keeps the PIN field after a wrong PIN and says so', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValueOnce({ state: 'confirmed', pin: true }).mockRejectedValueOnce(await err(403, 'pin_wrong'))
    const w = await mountPage('#code=ABCDEFGH')
    await tick()
    await w.find('[data-test="pin"]').setValue('0000')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('[data-test="pin"]').exists()).toBe(true)
    expect(w.text()).toContain('Wrong PIN')
    expect(setProfileToken).not.toHaveBeenCalled()
  })

  it('shows a no from the TV and stores nothing', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValue({ state: 'denied' })
    const w = await mountPage('#code=ABCDEFGH')
    await tick()
    expect(w.find('[data-test="ended"]').text()).toContain('declined on the TV')
    expect(setProfileToken).not.toHaveBeenCalled()
    await tick(10000)
    expect(session).toHaveBeenCalledTimes(1)
  })

  it('says a wrong code plainly and lets the visitor type another', async () => {
    claim.mockRejectedValue(await err(403, 'tv_pair_code_wrong'))
    const w = await mountPage('#code=ABCDEFGH')
    expect(w.text()).toContain('incorrect or has expired')
    expect(w.find('[data-test="code"]').exists()).toBe(true)
  })

  it('says it when the codes are locked', async () => {
    claim.mockRejectedValue(await err(429, 'tv_pair_locked'))
    const w = await mountPage('#code=ABCDEFGH')
    expect(w.text()).toContain('Too many wrong codes')
  })

  it('ends when the request is unknown to the box', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockRejectedValue(await err(404, 'tv_pair_not_found'))
    const w = await mountPage('#code=ABCDEFGH')
    await tick()
    expect(w.find('[data-test="ended"]').text()).toContain('has expired')
  })

  it('gives up polling after the request must have run out', async () => {
    claim.mockResolvedValue({ id: 'r1', secret: 's1', expiresIn: 180 })
    session.mockResolvedValue({ state: 'pending' })
    const w = await mountPage('#code=ABCDEFGH')
    await tick(5 * 60 * 1000)
    expect(w.find('[data-test="ended"]').exists()).toBe(true)
    const n = session.mock.calls.length
    await tick(30000)
    expect(session.mock.calls.length).toBe(n)
  })
})
