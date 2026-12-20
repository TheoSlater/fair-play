/** A Track Record story for a range of office days. */
import { useQuery } from "@tanstack/react-query"
import { api } from "@/lib/api/endpoints"

export function useRecord(range: { from: string; to: string } | null) {
  return useQuery({
    queryKey: ["record", range?.from, range?.to],
    queryFn: ({ signal }) => api.record(range?.from ?? "", range?.to ?? "", signal),
    enabled: !!range,
    staleTime: 5 * 60_000,
  })
}
