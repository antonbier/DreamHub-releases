// The address of the page you are on, over the box's HTTPS port
// (docs/PLAN_LIVE_TV.md, L5). `loc` is a Location (or the same fields).
export function secureAddress(loc: Pick<Location, 'hostname' | 'pathname' | 'search' | 'hash'>, port: string): string {
  return `https://${loc.hostname}:${port}${loc.pathname}${loc.search}${loc.hash}`
}
