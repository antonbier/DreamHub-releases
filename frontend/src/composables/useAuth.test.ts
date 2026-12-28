import { beforeEach, describe, expect, it, vi } from 'vitest'

// One identity check at startup, shared by the route guard and the app
// shell, so two answers can never disagree (report B02).
const whoami = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({
  api: { whoami, profiles: { endSession: vi.fn(), setMySimple: vi.fn() } },
  ApiError: class ApiError extends Error {
    // Same argument order as the real class (api/client.ts).
    constructor(
      public status: number,
      public code: string,
      message = '',
    ) {
      super(message)
    }
  },
}))

import { ApiError } from '@/api/client'
import { authState } from '@/api/authState'
import { useAuth } from './useAuth'

const who = { username: 'a', role: 'admin', permissions: [] }

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('useAuth.check', () => {
  beforeEach(() => {
    whoami.mockReset()
    authState.checked = false
    authState.authenticated = false
    authState.profileRequired = false
    authState.unreachable = false
    authState.unreachableDetail = ''
  })

  it('callers during one pending check share a single request', async () => {
    const d = deferred<typeof who>()
    whoami.mockReturnValueOnce(d.promise)
    const { check } = useAuth()
    const a = check()
    const b = check()
    d.resolve(who)
    await Promise.all([a, b])
    expect(whoami).toHaveBeenCalledTimes(1)
    expect(authState.authenticated).toBe(true)
  })

  it('a failure is seen by both callers, and an explicit retry asks again', async () => {
    const d = deferred<typeof who>()
    whoami.mockReturnValueOnce(d.promise).mockResolvedValueOnce(who)
    const { check } = useAuth()
    const a = check()
    const b = check()
    d.reject(new TypeError('offline'))
    await Promise.all([a, b])
    expect(whoami).toHaveBeenCalledTimes(1)
    expect(authState.unreachable).toBe(true)
    expect(authState.authenticated).toBe(false)
    await check()
    expect(whoami).toHaveBeenCalledTimes(2)
    expect(authState.unreachable).toBe(false)
    expect(authState.authenticated).toBe(true)
  })

  it('a 401 means the login form, not an error screen', async () => {
    whoami.mockRejectedValueOnce(new ApiError(401, 'unauthorized', 'Unauthorized'))
    await useAuth().check()
    expect(authState.unreachable).toBe(false)
    expect(authState.authenticated).toBe(false)
    expect(authState.checked).toBe(true)
  })

  it('an answer that arrives after logout does not sign the visitor back in', async () => {
    const d = deferred<typeof who>()
    whoami.mockReturnValueOnce(d.promise)
    const { check, logout } = useAuth()
    const pending = check()
    logout()
    d.resolve(who)
    await pending
    expect(authState.authenticated).toBe(false)
    expect(authState.checked).toBe(true)
  })
})
