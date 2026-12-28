import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createApp, h } from 'vue'
import en from '@/locales/en.json'
import { ApiError } from '@/api/client'
import { usePlanError } from './usePlanError'

describe('usePlanError: a rollback that could not be confirmed (F-027)', () => {
  it('names the channels that may still be changed', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    let message = ''
    createApp({ setup() { message = usePlanError().planErrorMessage(new ApiError(409, 'channels_lock_unconfirmed', 'x', undefined, { channels: ['RTL', 'ZDF'] } as never)); return () => h('div') } }).use(i18n).mount(document.createElement('div'))
    expect(message).toContain('RTL and ZDF')
    expect(message).toContain('could not confirm')
  })
})
