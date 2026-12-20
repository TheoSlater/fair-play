/** Your own stats, per period. Opening the profile warms both periods. */
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect } from "react"
import { api } from "@/lib/api/endpoints"
import type { StatsPeriod } from "@/lib/api/types"

const statsQuery = (person: string, period: StatsPeriod) => ({
  queryKey: ["my-stats", person, period] as const,
  queryFn: ({ signal }: { signal: AbortSignal }) => api.myStats(period, signal),
  staleTime: 60_000,
})

export function useMyStats(person: string, period: StatsPeriod) {
  return useQuery(statsQuery(person, period))
}

export function usePrefetchMyStats(person: string | undefined, enabled: boolean) {
  const client = useQueryClient()
  useEffect(() => {
    if (!person || !enabled) return
    void client.prefetchQuery(statsQuery(person, "month"))
    void client.prefetchQuery(statsQuery(person, "all"))
  }, [client, person, enabled])
}
