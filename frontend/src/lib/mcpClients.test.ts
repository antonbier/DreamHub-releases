import { describe, expect, it } from 'vitest'
import { mcpSnippet, mcpUrl } from './mcpClients'

describe('mcpClients', () => {
  const url = mcpUrl('http://192.168.1.20:8765/')
  it('builds the endpoint from the origin', () => {
    expect(url).toBe('http://192.168.1.20:8765/mcp')
  })
  it('puts the real url and token into every snippet', () => {
    for (const c of ['claude-code', 'cursor', 'vscode', 'other'] as const) {
      const s = mcpSnippet(c, url, 'dh_real')
      expect(s.text).toContain(url)
      expect(s.text).toContain('Bearer dh_real')
    }
  })
  it('emits valid JSON for the file based clients', () => {
    expect(JSON.parse(mcpSnippet('cursor', url, 't').text).mcpServers.dreamhub.url).toBe(url)
    expect(JSON.parse(mcpSnippet('vscode', url, 't').text).servers.dreamhub.type).toBe('http')
  })
  it('uses the claude mcp add command for Claude Code', () => {
    expect(mcpSnippet('claude-code', url, 't').text.startsWith('claude mcp add --transport http dreamhub ')).toBe(true)
  })
})
