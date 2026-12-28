import { describe, expect, it } from 'vitest'
import { axeViolations } from './axe'

describe('axe helper', () => {
  it('actually reports a violation (so a clean result means something)', async () => {
    const el = document.createElement('div')
    el.innerHTML = '<button></button><img src="x.png"><input type="text">'
    const v = await axeViolations(el)
    expect(v.join(' ')).toContain('button-name')
    expect(v.join(' ')).toContain('image-alt')
    expect(v.join(' ')).toContain('label')
  })
})
