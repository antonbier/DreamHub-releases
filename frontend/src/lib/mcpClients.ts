// Per-client connection text for the Connect tab (docs/archive/assistant/UX_PLAN.md,
// U4): built from the real endpoint and the real token, never a placeholder
// that looks like one. Claude Desktop and claude.ai are deliberately absent
// (they need OAuth or a helper program; MCP_PLAN.md).
export type McpClientId = 'claude-code' | 'cursor' | 'vscode' | 'other'

export const MCP_CLIENTS: McpClientId[] = ['claude-code', 'cursor', 'vscode', 'other']

export interface McpSnippet {
  /** Where to run or paste it (a translation key suffix, see connect.where.*). */
  where: 'terminal' | 'cursorFile' | 'vscodeFile' | 'generic'
  text: string
}

export function mcpUrl(origin: string): string {
  return `${origin.replace(/\/+$/, '')}/mcp`
}

export function mcpSnippet(client: McpClientId, url: string, token: string): McpSnippet {
  const bearer = `Bearer ${token}`
  switch (client) {
    case 'claude-code':
      return {
        where: 'terminal',
        text: `claude mcp add --transport http dreamhub ${url} \\\n  --header "Authorization: ${bearer}"`,
      }
    case 'cursor':
      return {
        where: 'cursorFile',
        text: JSON.stringify({ mcpServers: { dreamhub: { url, headers: { Authorization: bearer } } } }, null, 2),
      }
    case 'vscode':
      return {
        where: 'vscodeFile',
        text: JSON.stringify({ servers: { dreamhub: { type: 'http', url, headers: { Authorization: bearer } } } }, null, 2),
      }
    default:
      return { where: 'generic', text: `URL: ${url}\nHeader: Authorization: ${bearer}` }
  }
}
