// The simple view's text size (docs/SIMPLEVIEW_PLAN.md, E4). It belongs to
// the device, like the appearance does (a phone held close, a tablet across the
// room): remembered in the browser, not in the profile. The simple view's
// shell scales with CSS `zoom`, so every size in it grows together; the
// normal view keeps the browser's own zoom, which a desktop already has.
import { computed, ref } from 'vue'

export const TEXT_SIZES = ['smallest', 'small', 'normal', 'large', 'larger'] as const
export type TextSize = (typeof TEXT_SIZES)[number]

// "normal" stays the default; the two smaller steps are for a screen held at
// arm's length, where the simple view's large type is more than needed.
const ZOOM: Record<TextSize, number> = { smallest: 0.72, small: 0.86, normal: 1, large: 1.15, larger: 1.3 }
const STORAGE_KEY = 'dreamhub.textSize'

function stored(): TextSize {
  try {
    const v = localStorage.getItem(STORAGE_KEY)
    return TEXT_SIZES.find((s) => s === v) ?? 'normal'
  } catch {
    return 'normal'
  }
}

const size = ref<TextSize>(stored())

export function useTextSize() {
  function set(next: TextSize) {
    size.value = next
    try {
      localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // Storage blocked: it works for this visit, it just isn't remembered.
    }
  }
  const index = computed(() => TEXT_SIZES.indexOf(size.value))
  return {
    size,
    zoom: computed(() => ZOOM[size.value]),
    canGrow: computed(() => index.value < TEXT_SIZES.length - 1),
    canShrink: computed(() => index.value > 0),
    grow: () => set(TEXT_SIZES[Math.min(index.value + 1, TEXT_SIZES.length - 1)]),
    shrink: () => set(TEXT_SIZES[Math.max(index.value - 1, 0)]),
    set,
  }
}
