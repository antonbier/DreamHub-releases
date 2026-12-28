// How many proposals wait for a person: the badge on the AI Center's menu
// item and tab. The Inbox tab is the source of truth for the list and
// pushes its count here when it changes; the shell refreshes it on its own.
import { defineStore } from 'pinia'
import { api } from '@/api/client'

// Every explicit count or refresh moves this on; an older refresh that comes
// back later finds it changed and is dropped (report L04).
let generation = 0
// A page change is not a reason to ask again within this time; the first
// read, the inbox itself and an explicit `force` always are (report E06).
const FRESH_MS = 60_000
let lastRead = 0
let inFlight: Promise<void> | null = null

export const useProposalsStore = defineStore('proposals', {
  state: () => ({ count: 0 }),
  actions: {
    set(n: number) {
      generation++
      lastRead = Date.now()
      this.count = n
    },
    // Callers while a read is out share it; a recent answer is kept unless forced.
    refresh(force = false): Promise<void> {
      if (inFlight && !force) return inFlight
      if (!force && Date.now() - lastRead < FRESH_MS) return Promise.resolve()
      const mine = ++generation
      const run = async () => {
        try {
          const n = (await api.proposals.list()).proposals.length
          if (mine === generation) {
            this.count = n
            lastRead = Date.now()
          }
        } catch {
          // A profile that may not see proposals, or a box that is away: no badge.
          if (mine === generation) this.count = 0
        }
      }
      const p: Promise<void> = run().finally(() => {
        if (inFlight === p) inFlight = null
      })
      inFlight = p
      return p
    },
  },
})

// For tests: forget what was read and when.
export function resetProposalReads() {
  generation = 0
  lastRead = 0
  inFlight = null
}
