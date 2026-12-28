import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ProgrammeCard from './ProgrammeCard.vue'

const base = { title: 'Tatort', serviceName: 'Das Erste HD', start: 1, duration: 60, time: '8:15 PM', now: 0 }
function mountIt(info: unknown) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(ProgrammeCard, {
    props: { ...base, info: info as never },
    global: { plugins: [i18n], stubs: { PosterImage: { template: '<span data-test="poster" />' }, ChannelLogo: true, RatingBadge: true } },
  })
}

describe('ProgrammeCard poster', () => {
  it('keeps the box while the lookup runs, so the card does not jump', () => {
    expect(mountIt(undefined).find('[data-test="poster"]').exists()).toBe(true)
  })
  it('gives the text the whole card when there is no picture to expect', () => {
    expect(mountIt(null).find('[data-test="poster"]').exists()).toBe(false)
    expect(mountIt({ kind: 'movie' }).find('[data-test="poster"]').exists()).toBe(false)
  })
  it('shows the poster when there is one', () => {
    expect(mountIt({ kind: 'movie', poster: '/p.jpg' }).find('[data-test="poster"]').exists()).toBe(true)
  })
})
