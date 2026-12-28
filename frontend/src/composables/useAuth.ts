// Drives the login gate (App.vue), LoginScreen.vue and the profile picker
// against GET /api/v1/whoami — see src/api/authState.ts for why the app
// manages Basic Auth itself instead of the browser's native prompt, and
// docs/archive/PROFILES_PLAN.md for profiles.
import { computed, ref } from 'vue'
import { api, ApiError } from '@/api/client'
import { authState, clearCredentials, setCredentials, setProfileToken } from '@/api/authState'
import type { Permission, WhoAmI } from '@/api/types'

const me = ref<WhoAmI | null>(null)
// The one startup check in flight, and a counter that a login or logout bumps
// so an older answer cannot overrule it.
let pendingCheck: Promise<void> | null = null
let authEpoch = 0
const username = computed(() => me.value?.username ?? null)
const role = computed(() => me.value?.role ?? null)
// Whether the profile sees the simple view (docs/SIMPLEVIEW_PLAN.md).
// Whether DreamHub runs as the container image (docs/archive/PLAN_UNRAID.md).
const container = computed(() => me.value?.container === true)
const simple = computed(() => me.value?.simple === true)

// can asks what the server will allow — to leave out buttons it would
// refuse. The server checks anyway; this is only so viewers don't see them.
function can(p: Permission): boolean {
  return me.value?.permissions.includes(p) ?? false
}

function isProfileError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 401 && (err.code === 'profile_required' || err.code === 'profile_session_invalid')
}

export function useAuth() {
  // Tries whoami with whatever credentials (if any) are already on hand —
  // at startup and on every retry from the connectivity screen. Callers that
  // arrive while a check is out share it, so the route guard and the app
  // shell can never act on two different answers (report B02).
  function check(): Promise<void> {
    if (pendingCheck) return pendingCheck
    const mine = authEpoch
    const run = async () => {
      let outcome: { who: WhoAmI } | { error: unknown }
      try {
        outcome = { who: await api.whoami() }
      } catch (err) {
        outcome = { error: err }
      }
      // A login or logout happened while the answer was out: it decides.
      if (mine === authEpoch) applyCheck(outcome)
      authState.checked = true
    }
    pendingCheck = run().finally(() => {
      pendingCheck = null
    })
    return pendingCheck
  }

  function applyCheck(outcome: { who: WhoAmI } | { error: unknown }) {
    if ('who' in outcome) {
      me.value = outcome.who
      authState.authenticated = true
      authState.profileRequired = false
      authState.unreachable = false
      authState.unreachableDetail = ''
      return
    }
    const err = outcome.error
    // The door opened, but this device has no profile yet.
    authState.authenticated = isProfileError(err)
    authState.profileRequired = isProfileError(err)
    authState.unreachable = !(err instanceof ApiError && err.status === 401)
    authState.unreachableDetail = authState.unreachable
      ? `${window.location.host} · ${err instanceof ApiError ? `HTTP ${err.status} ${err.code}` : String(err)}`
      : ''
  }

  // Submits credentials and confirms them against whoami before
  // committing to them, so a wrong password never gets stored.
  async function login(user: string, password: string): Promise<{ ok: true } | { ok: false; message: string }> {
    authEpoch++
    setCredentials({ username: user, password })
    try {
      me.value = await api.whoami()
      authState.authenticated = true
      return { ok: true }
    } catch (err) {
      if (isProfileError(err)) {
        authState.authenticated = true
        authState.profileRequired = true
        return { ok: true }
      }
      clearCredentials()
      authState.authenticated = false
      if (err instanceof ApiError && err.status === 401) {
        return { ok: false, message: 'wrong' }
      }
      return { ok: false, message: 'network' }
    }
  }

  function logout() {
    authEpoch++
    clearCredentials()
    authState.authenticated = false
    me.value = null
  }

  // Leaves the profile on this device and shows the picker again; the page
  // reloads after the next pick so no view keeps the old profile's data.
  async function switchProfile() {
    try {
      await api.profiles.endSession()
    } catch {
      // Signed out locally either way.
    }
    setProfileToken(null)
    me.value = null
    authState.profileRequired = true
  }

  // Switches the simple view for this profile; the shell follows at once.
  async function setSimple(on: boolean) {
    await api.profiles.setMySimple(on)
    if (me.value) me.value = { ...me.value, simple: on }
  }

  return { authState, me, username, role, simple, container, can, check, login, logout, switchProfile, setSimple }
}
