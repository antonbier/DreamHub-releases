import { describe, expect, it } from 'vitest'
import { EXAMPLES, topicFor } from './helpTopics'

describe('help topics', () => {
  it('maps pages to guide sections', () => {
    expect(topicFor('/')).toBe('home')
    expect(topicFor('/media')).toBe('recordings')
    expect(topicFor('/media/folder')).toBe('recordings')
    expect(topicFor('/iptv')).toBe('iptv')
    expect(topicFor('/settings/ai')).toBe('setup-assistant')
    expect(topicFor('/settings')).toBe('setup-assistant')
    expect(topicFor('/settings/profiles')).toBe('profiles')
    expect(topicFor('/settings/boxes')).toBe('boxes')
    expect(topicFor('/settings/access')).toBe('tokens')
    expect(topicFor('/easy/tv')).toBe('simple-view')
    expect(topicFor('/discovery', 'assistant')).toBe('ai-assistant')
    expect(topicFor('/discovery', 'connect')).toBe('mcp')
    expect(topicFor('/discovery')).toBe('recommendations')
    expect(topicFor('/somewhere-new')).toBe('home')
  })

  it('opens the series article on the Series tab and the timer article on the list', () => {
    expect(topicFor('/timers', 'series')).toBe('series')
    expect(topicFor('/timers/series/12')).toBe('series')
    expect(topicFor('/timers')).toBe('timers')
    expect(topicFor('/timers', 'other')).toBe('timers')
  })

  it('does not take /mediafoo for /media', () => {
    expect(topicFor('/mediafoo')).toBe('home')
  })

  it('opens existing pages with the start filled in', () => {
    const t = (k: string) => k
    expect(EXAMPLES.automations[0].to(t)).toEqual({ path: '/automation', query: { template: 'recordingFinished' } })
    expect(EXAMPLES['ai-assistant'][0].to(t)).toEqual({ path: '/discovery', query: { tab: 'assistant', q: 'help.examples.askWeekText' } })
  })
})
