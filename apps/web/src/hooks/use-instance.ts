/**
 * The instance's public settings through TanStack Query. The live stream
 * writes each change (with its revision) into the same cache entry; without
 * the stream the query refreshes every few minutes.
 */
import { useQuery } from "@tanstack/react-query"
import { useEffect, useMemo } from "react"
import { INSTANCE_KEY, useLiveConnected } from "@/hooks/use-live-state"
import { api } from "@/lib/api/endpoints"
import { DEFAULT_INSTANCE, setCurrentInstance, termsFor, type Instance, type Terms } from "@/lib/instance"

export { INSTANCE_KEY }

export function useInstance(): Instance {
  const live = useLiveConnected()
  const { data } = useQuery({
    queryKey: INSTANCE_KEY,
    queryFn: ({ signal }) => api.instance(signal),
    staleTime: live ? Infinity : 5 * 60_000,
    retry: false,
  })
  return data ?? DEFAULT_INSTANCE
}

export function useTerms(): Terms {
  const { room } = useInstance()
  return useMemo(() => termsFor(room), [room])
}

/** Keeps currentInstance() in step for formatters outside React. Mount once. */
export function useInstanceSync() {
  const instance = useInstance()
  useEffect(() => { setCurrentInstance(instance) }, [instance])
}
