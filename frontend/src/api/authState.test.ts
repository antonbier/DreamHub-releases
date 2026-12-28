import { describe, expect, it, vi } from 'vitest'
import { authHeader, authState, handleUnauthorized, setProfileToken } from './authState'

const decode = (header: string | undefined) => {
  const bin = atob((header ?? '').replace('Basic ', ''))
  return new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0)))
}

describe('authHeader', () => {
  it('sends nothing without credentials', () => {
    authState.credentials = null
    expect(authHeader()).toBeUndefined()
  })

  it('encodes the credentials as UTF-8, as the server compares them', () => {
    for (const password of ['plain-pass1', 'pässwort1', 'Größe-ß-1', '€uro-пароль-密码']) {
      authState.credentials = { username: 'admin', password }
      expect(decode(authHeader())).toBe(`admin:${password}`)
    }
  })

  it('does not throw for characters above Latin-1', () => {
    authState.credentials = { username: 'admin', password: '€€€€€€€€' }
    expect(() => authHeader()).not.toThrow()
  })
})

describe('handleUnauthorized', () => {
  it('a tab whose profile session ended takes over the profile another tab chose', () => {
    setProfileToken('old')
    // The other tab switched the profile: new token on the device.
    localStorage.setItem('dreamhub.profile', 'new')
    const reload = vi.fn()
    handleUnauthorized('profile_session_invalid', reload)
    expect(reload).toHaveBeenCalledOnce()
    expect(authState.profileToken).toBe('new')
    expect(localStorage.getItem('dreamhub.profile')).toBe('new')
    expect(authState.profileRequired).toBe(false)
  })

  it('shows the picker when no other profile was chosen', () => {
    setProfileToken('old')
    authState.profileRequired = false
    const reload = vi.fn()
    handleUnauthorized('profile_session_invalid', reload)
    expect(reload).not.toHaveBeenCalled()
    expect(authState.profileToken).toBeNull()
    expect(localStorage.getItem('dreamhub.profile')).toBeNull()
    expect(authState.profileRequired).toBe(true)
  })
})
