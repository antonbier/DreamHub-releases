// Package mcp serves the Model Context Protocol endpoint /mcp
// (docs/assistant/MCP_PLAN.md): a thin door onto the capability catalog for
// an assistant the owner already uses.
//
// Transport is streamable HTTP, POST only and stateless: no session ids, no
// server-sent streams, so nothing is held per client between requests. The
// caller authenticates with a bearer token of kind mcp. Reading tools return
// data; writing tools return a proposal. There is no tool that applies a
// plan, and nothing in this package could — a person confirms in DreamHub.
package mcp
