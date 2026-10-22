// TestOutcome is the last one-click connectivity test stored on a provider
// or a model.
export type TestOutcome = {
  last_test_at: string | null
  last_test_ok: boolean
  last_test_latency_ms: number
  last_test_error: string
}

export const formatLatency = (ms: number) => (ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`)

// toggleInSet returns a copy of ids with id added or removed.
export const toggleInSet = (ids: Set<number>, id: number, on: boolean) => {
  const next = new Set(ids)
  if (on) next.add(id)
  else next.delete(id)
  return next
}
