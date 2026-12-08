import { useEffect, useSyncExternalStore } from "react"
import { actions } from "@fider/services"
import { VoteBudget } from "@fider/models"

/**
 * Module-level shared vote budget state. Every PointVoteControl on a page reads
 * the same snapshot, so a list of posts triggers a single budget request and all
 * controls stay in sync after an allocation change.
 */
interface VoteBudgetState {
  budget: VoteBudget | null
  loading: boolean
  error: boolean
}

let state: VoteBudgetState = { budget: null, loading: false, error: false }
const listeners = new Set<() => void>()
let inflight: Promise<VoteBudget | null> | null = null

function setState(patch: Partial<VoteBudgetState>) {
  state = { ...state, ...patch }
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function getSnapshot(): VoteBudgetState {
  return state
}

/** Fetches the current user's budget, deduplicating concurrent calls. */
export async function refreshVoteBudget(): Promise<VoteBudget | null> {
  if (inflight) {
    await inflight
    return state.budget
  }

  setState({ loading: true, error: false })
  inflight = (async () => {
    const response = await actions.getVoteBudget()
    if (response.ok && response.data) {
      setState({ budget: response.data, loading: false, error: false })
      return response.data
    }
    setState({ loading: false, error: true })
    return null
  })()

  try {
    return await inflight
  } finally {
    inflight = null
  }
}

/** Updates the shared budget immediately after a successful allocation. */
export function setCachedVoteBudget(budget: VoteBudget) {
  setState({ budget, loading: false, error: false })
}

export interface UseVoteBudgetResult extends VoteBudgetState {
  refresh: () => Promise<VoteBudget | null>
  setBudget: (budget: VoteBudget) => void
}

/**
 * Loads and subscribes to the current user's point budget. Pass enabled=false
 * for tenants in the legacy one-vote mode, where no request is made.
 */
export function useVoteBudget(enabled: boolean): UseVoteBudgetResult {
  const snapshot = useSyncExternalStore(subscribe, getSnapshot, getSnapshot)

  useEffect(() => {
    if (enabled && state.budget === null && !state.loading) {
      void refreshVoteBudget()
    }
  }, [enabled])

  return {
    ...snapshot,
    refresh: refreshVoteBudget,
    setBudget: setCachedVoteBudget,
  }
}
