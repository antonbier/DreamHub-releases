// ControlHub's virtual remote, shared between its own page and the side
// panel that can be opened on every page (RemotePanel.vue): whether that
// panel is open (remembered per browser, like the sidebar's collapsed
// state), the box's standby state, and a counter that goes up after every
// key the box accepted — screenshots watch it to refresh themselves, so a
// key press shows its result without a manual reload.
import { defineStore } from 'pinia'
import { api } from '@/api/client'
import { KEY } from '@/lib/remoteKeys'

const PANEL_KEY = 'dreamhub.remotePanelOpen'

function readPanelOpen(): boolean {
  try {
    return localStorage.getItem(PANEL_KEY) === '1'
  } catch {
    return false
  }
}

// How long the box needs to draw its question and to close the player.
const STOP_WAIT_MS = 1200
const pause = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))
// Whether the box plays a file (a recording) right now; unknown counts as no.
async function playsFile(): Promise<boolean> {
  try {
    return (await api.control.current()).kind === 'recording'
  } catch {
    return false
  }
}

export const useRemoteStore = defineStore('remote', {
  state: () => ({
    panelOpen: readPanelOpen(),
    inStandby: false,
    // The last failed key press (an ApiError or network error), for the
    // component showing it to translate via usePlanError; null once a
    // later key goes through.
    lastError: null as unknown,
    keysSent: 0,
    // "Stop" is working its way through the box's question (stopPlayback).
    stopping: false,
  }),
  actions: {
    setPanelOpen(open: boolean) {
      this.panelOpen = open
      try {
        localStorage.setItem(PANEL_KEY, open ? '1' : '0')
      } catch {
        // Storage blocked: the panel still works, it just isn't remembered.
      }
    },
    togglePanel() {
      this.setPanelOpen(!this.panelOpen)
    },
    async loadPower() {
      try {
        this.inStandby = (await api.control.power()).inStandby
      } catch {
        // Keep the last known state rather than flashing a wrong banner.
      }
    },
    // Ends the film or recording that plays on the box and goes back to the
    // picture it came from. The box's movie player asks "Stop playing this
    // movie?" on the TV (config.usage.on_movie_stop is "ask" by default), and
    // the first answer, "Yes", is already marked — so while the film still
    // plays after the STOP key, OK answers the question. OK is sent only then:
    // on the live picture it would open the channel list.
    async stopPlayback() {
      if (this.stopping) return
      this.stopping = true
      try {
        const wasFilm = await playsFile()
        await this.sendKey(KEY.STOP)
        if (!wasFilm) return
        for (let i = 0; i < 2; i++) {
          await pause(STOP_WAIT_MS)
          if (!(await playsFile())) return
          await this.sendKey(KEY.OK)
        }
      } finally {
        this.stopping = false
      }
    },
    async sendKey(code: number) {
      try {
        await api.control.sendKey(code)
        this.lastError = null
        this.keysSent++
        if (code === KEY.POWER) await this.loadPower()
      } catch (err) {
        this.lastError = err
      }
    },
  },
})
