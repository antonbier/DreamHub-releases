import { describe, expect, it } from 'vitest'
import { boxWebUrl } from './boxWeb'

describe('boxWebUrl', () => {
  it('opens the box DreamHub runs on at the page host, over http', () => {
    expect(boxWebUrl({ full: true }, '192.168.1.55', '/autotimereditor/')).toBe('http://192.168.1.55/autotimereditor/')
  })
  it("opens another box at its own WebControl address, port included", () => {
    expect(boxWebUrl({ full: false, url: 'http://192.168.1.20:8080/' }, '192.168.1.55', '/autotimereditor/')).toBe('http://192.168.1.20:8080/autotimereditor/')
  })
  it("opens the box at its LAN address when the page is behind a reverse proxy", () => {
    expect(boxWebUrl({ full: true }, 'dreamhub.example.org', '/serienrecorderui/', '192.168.1.50:8765')).toBe('http://192.168.1.50/serienrecorderui/')
    expect(boxWebUrl({ full: true }, 'dreamhub.example.org', '/x/')).toBe('http://dreamhub.example.org/x/')
    expect(boxWebUrl({ full: true }, 'box.local', '/x/', '192.168.1.50:8765')).toBe('http://box.local/x/')
    expect(boxWebUrl({ full: true }, '192.168.1.55', '/x/', '10.0.0.9:8765')).toBe('http://192.168.1.55/x/')
  })
  it('has no link where the address is unknown or loopback', () => {
    expect(boxWebUrl({ full: false }, '192.168.1.55', '/x/')).toBe('')
    expect(boxWebUrl({ full: true }, 'localhost', '/x/')).toBe('')
    expect(boxWebUrl({ full: false, url: 'http://127.0.0.1' }, 'x', '/x/')).toBe('')
    expect(boxWebUrl(undefined, 'x', '/x/')).toBe('')
  })
})
