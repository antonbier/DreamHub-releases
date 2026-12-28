// The boxes this profile may use and the one this page is about
// (docs/MULTIDEVICE_PLAN.md, M3). Which box is chosen by the address
// (lib/box.ts); changing it loads the page again at the new address.
import { defineStore } from 'pinia'
import { api, ApiError } from '@/api/client'
import { activeBoxId, boxUrl, pathWithoutBox, rememberBox } from '@/lib/box'
import type { BoxInfo } from '@/api/types'

let readGeneration = 0
type Wake = { timer: ReturnType<typeof setTimeout> | undefined }
const wakes = new Map<string, Wake>()

export const useBoxesStore = defineStore('boxes', {
  state: () => ({
    boxes: [] as BoxInfo[],
    defaultId: '',
    loaded: false,
    // Boxes that were just switched on and are being watched until they answer.
    waking: [] as string[],
  }),
  getters: {
    // The boxes the profile may use: what the selector offers.
    allowed: (state): BoxInfo[] => state.boxes.filter((b) => b.allowed),
    // A household with one box sees nothing new: no selector, no strip.
    multi(): boolean {
      return this.allowed.length >= 2
    },
    activeId: (state): string => activeBoxId || state.defaultId,
    active(): BoxInfo | undefined {
      return this.boxes.find((b) => b.id === this.activeId)
    },
    others(): BoxInfo[] {
      return this.allowed.filter((b) => b.id !== this.activeId)
    },
  },
  actions: {
    // Every read takes a number; only the newest one may change what is shown,
    // so a slow older answer ("offline") cannot undo a newer one ("online").
    async load() {
      const mine = ++readGeneration
      try {
        const res = await api.boxes.list()
        if (mine !== readGeneration) return
        this.boxes = res.boxes
        this.defaultId = res.default
      } catch (err) {
        if (mine !== readGeneration) return
        // The address (or the remembered box) names a box that is gone or
        // not this profile's: back to the first box.
        if (err instanceof ApiError && (err.code === 'box_not_found' || err.code === 'box_forbidden') && activeBoxId) {
          rememberBox('')
          window.location.replace(pathWithoutBox())
        }
      } finally {
        this.loaded = true
      }
    },
    // Who is reachable changes without anyone asking: look again quietly.
    async refresh() {
      const mine = ++readGeneration
      try {
        const res = await api.boxes.list()
        if (mine !== readGeneration) return
        this.boxes = res.boxes
        this.defaultId = res.default
      } catch {
        // Keep what is shown.
      }
    },
    // The box was just switched on: look again every ten seconds, for up to
    // three minutes or until it answers (it takes a minute or two to boot).
    // One watcher per box: asking again while it runs does nothing.
    watchWake(id: string) {
      if (wakes.has(id)) return
      if (!this.waking.includes(id)) this.waking.push(id)
      // This run's own entry: a read that comes back after the watcher was
      // stopped and started again belongs to the old run and must not plan
      // anything (checking only the box id would let it, report P2).
      const mine: Wake = { timer: undefined }
      wakes.set(id, mine)
      let tries = 0
      const finish = () => {
        clearTimeout(mine.timer)
        if (wakes.get(id) === mine) wakes.delete(id)
        this.waking = this.waking.filter((w) => w !== id)
      }
      const tick = async () => {
        tries++
        await this.refresh()
        if (wakes.get(id) !== mine) return
        const online = this.boxes.find((b) => b.id === id)?.online
        if (online || tries >= 18) {
          finish()
          return
        }
        mine.timer = setTimeout(() => void tick(), 10_000)
      }
      mine.timer = setTimeout(() => void tick(), 5_000)
    },
    // Leaving the signed-in shell: no watcher outlives it.
    stopWatching() {
      for (const w of wakes.values()) clearTimeout(w.timer)
      wakes.clear()
      this.waking = []
    },
    select(id: string) {
      if (id === this.activeId) return
      const target = id === this.defaultId ? '' : id
      rememberBox(target)
      window.location.assign(boxUrl(target, pathWithoutBox()))
    },
  },
})
