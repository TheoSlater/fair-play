/** Vibe Studio data: options and saved vibes, live previews, saving and playing. */
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect, useState } from "react"
import { LIVE_KEY } from "./use-live-state"
import { keys, recoverQueue, useSources, writeQueue } from "./use-server"
import { studioApi, type SavedVibe, type Studio, type VibeConfig } from "@/lib/api/vibe-studio"
import { configKey } from "@/components/vibes/studio"

const STUDIO_KEY = ["vibe-studio"] as const

function useSourceKey() {
  const sources = useSources()
  return [...(sources ?? [])].sort().join(",")
}

export function useStudio(enabled: boolean) {
  const sources = useSourceKey()
  return useQuery({ queryKey: [...STUDIO_KEY, sources], queryFn: ({ signal }) => studioApi.studio(signal), enabled, staleTime: 60_000 })
}

/** Settles a fast-changing value once it has held still for wait ms. */
function useSettled<T>(value: T, wait: number): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), wait)
    return () => clearTimeout(timer)
  }, [value, wait])
  return settled
}

/**
 * A preview of config, asked for once the dials rest. The last preview stays
 * up while the next loads; `pending` is true from the first change, so the
 * preview dims on the next paint.
 */
export function usePreview(config: VibeConfig, enabled: boolean) {
  const sources = useSourceKey()
  const text = configKey(config)
  const settled = useSettled(text, 220)
  const query = useQuery({
    queryKey: ["vibe-preview", sources, settled],
    queryFn: ({ signal }) => studioApi.preview(JSON.parse(settled) as VibeConfig, signal),
    enabled,
    placeholderData: keepPreviousData,
    staleTime: config.discovery > 0 ? 0 : 60_000,
    retry: false,
  })
  return { ...query, pending: settled !== text || query.isFetching }
}

const setSaved = (client: ReturnType<typeof useQueryClient>, saved: SavedVibe[]) =>
  client.setQueriesData<Studio>({ queryKey: STUDIO_KEY }, (old) => (old ? { ...old, saved } : old))

export function useSaveVibe() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ config, name, id }: { config: VibeConfig; name: string; id?: string }) => studioApi.save(config, name, id),
    onSuccess: ({ saved }) => setSaved(client, saved),
  })
}

/** Deleting takes the vibe off the list at once and puts it back if the server refuses. */
export function useDeleteVibe() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => studioApi.remove(id),
    onMutate: async (id) => {
      await client.cancelQueries({ queryKey: STUDIO_KEY })
      const before = client.getQueriesData<Studio>({ queryKey: STUDIO_KEY })
      client.setQueriesData<Studio>({ queryKey: STUDIO_KEY }, (old) => old && { ...old, saved: old.saved.filter((v) => v.id !== id) })
      return { before }
    },
    onError: (_error, _id, context) => { for (const [key, data] of context?.before ?? []) client.setQueryData(key, data) },
    onSuccess: (saved) => setSaved(client, saved),
  })
}

export function usePlayStudioVibe() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ config, name }: { config: VibeConfig; name: string }) => studioApi.play(config, name),
    onSuccess: writeQueue(client),
    onSettled: () => {
      if (!client.getQueryData(LIVE_KEY)) return Promise.all([recoverQueue(client), client.invalidateQueries({ queryKey: keys.player })])
    },
  })
}
