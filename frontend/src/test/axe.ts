import axe from 'axe-core'

// Runs axe-core on a mounted component and returns the violations as short
// strings. happy-dom has no layout or computed colours, so the rules that need
// them (colour contrast, region/landmark placement of a fragment) are off:
// contrast is checked against the design tokens by hand (DESIGN.md), not here.
export async function axeViolations(el: Element): Promise<string[]> {
  document.body.appendChild(el)
  try {
    const res = await axe.run(el, {
      rules: {
        'color-contrast': { enabled: false },
        region: { enabled: false },
        'landmark-one-main': { enabled: false },
        'page-has-heading-one': { enabled: false },
      },
    })
    return res.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
  } finally {
    el.remove()
  }
}
