import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import { useAppForm } from './useAppForm'
import type { ComposeIssue } from '@/api/types'

function issueText(i: ComposeIssue, locale: 'en' | 'de' = 'en', from?: string): string {
  const i18n = createI18n({ legacy: false, locale, messages: { en, de } })
  let out = ''
  const C = defineComponent({
    setup() {
      out = useAppForm().issueText(i, from)
      return () => null
    },
  })
  mount(C, { global: { plugins: [i18n] } })
  return out
}

describe('issueText for a refused compose key', () => {
  it('names the service, the line and the way out', () => {
    const t = issueText({ code: 'unsupported_key', service: 'emby', key: 'user', line: 7, message: '' })
    expect(t).toContain('“user”')
    expect(t).toContain('service emby, line 7')
    expect(t).toContain('PUID')
  })

  it('shares one hint between keys that need the same answer', () => {
    expect(issueText({ code: 'unsupported_key', key: 'ulimits', message: '' })).toContain("can't pass this on")
    expect(issueText({ code: 'unsupported_key', key: 'extra_hosts', message: '' })).toContain("box's own network settings")
  })

  it('falls back to the list of what DreamHub reads', () => {
    expect(issueText({ code: 'unsupported_key', key: 'whatever', message: '' })).toContain('image, ports, volumes')
  })
})

describe('issueText for text that is not a compose file', () => {
  it('points to the image tab instead of printing empty quotes', () => {
    const t = issueText({ code: 'bad_value', message: 'the file must be a mapping' })
    expect(t).toContain('compose file')
    expect(t).toContain('Image name')
    expect(t).not.toContain('“”')
  })

  it('keeps the generic sentence when a key is named', () => {
    expect(issueText({ code: 'bad_value', service: 'a', key: 'ports', message: '' })).toContain('“ports”')
  })
})

describe('issueText for a bad value', () => {
  const issue: ComposeIssue = { code: 'bad_value', service: 'emby', key: 'ports', message: 'service emby: ports must be a list' }
  it('keeps the reason in every language, not only in the English server message', () => {
    expect(issueText(issue)).toContain('must be a list')
    expect(issueText(issue, 'de')).toContain('muss eine Liste sein')
  })
  it('falls back to the plain sentence for a reason it does not know', () => {
    expect(issueText({ ...issue, message: 'something else' })).toContain('has a value that can')
  })
})

describe('issueText on the image-name tab', () => {
  it('does not call an image name "the file"', () => {
    const i: ComposeIssue = { code: 'image_invalid', detail: 'Bad Image', message: '' }
    expect(issueText(i)).toContain('the file')
    const t = issueText(i, 'en', 'image')
    expect(t).toContain('on this tab')
    expect(t).not.toContain('the file')
  })
})
