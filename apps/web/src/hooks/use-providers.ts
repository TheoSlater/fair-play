/**
 * Music services for every browser (the live stream writes changes into the
 * same cache entry), and the admin provider queries and mutations the setup
 * and settings screens build on.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect, useMemo } from "react"
import { SERVICES_KEY, useLiveConnected } from "@/hooks/use-live-state"
import { setCurrentCatalogue } from "@/lib/services"
import { providersApi, type ProviderSettings, type ProviderTestKind, type ProvidersOverview, type PublicService } from "@/lib/api/providers"

export { SERVICES_KEY }

export const providerKeys = {
  overview: ["admin", "providers"] as const,
  settings: ["admin", "providers", "settings"] as const,
  setup: ["admin", "setup", "providers"] as const,
}

const NONE: PublicService[] = []

/** The services this instance offers, available or not. Empty until loaded. */
export function useServices(): PublicService[] {
  const live = useLiveConnected()
  const { data } = useQuery({
    queryKey: SERVICES_KEY,
    queryFn: ({ signal }) => providersApi.services(signal),
    staleTime: live ? Infinity : 5 * 60_000,
    retry: false,
  })
  return data ?? NONE
}

/** The custom catalogue, when one is configured and on. */
export function useCatalogue(): PublicService | undefined {
  const services = useServices()
  return useMemo(() => services.find((s) => s.kind === "catalogue"), [services])
}

/** Keeps the catalogue in step for formatters outside React. Mount once. */
export function useServicesSync() {
  const catalogue = useCatalogue()
  useEffect(() => { setCurrentCatalogue(catalogue) }, [catalogue])
}

/** Whether a service offers a capability (native radio, recordings, ...). */
export function useServiceCapability(service: string, capability: string): boolean {
  const services = useServices()
  return useMemo(() => services.some((s) => s.id === service && s.capabilities.includes(capability)), [services, service, capability])
}

export function useProvidersOverview(enabled = true) {
  return useQuery({ queryKey: providerKeys.overview, queryFn: ({ signal }) => providersApi.overview(signal), enabled, retry: false })
}

export function useProviderSettings(enabled = true) {
  return useQuery({ queryKey: providerKeys.settings, queryFn: ({ signal }) => providersApi.settings(signal), enabled, retry: false })
}

export function useProviderSetup(enabled = true) {
  return useQuery({ queryKey: providerKeys.setup, queryFn: ({ signal }) => providersApi.setup(signal), enabled, retry: false })
}

/** Stores {key, value}, or resets the key with value undefined. */
export function useSetProviderSetting() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ key, value }: { key: string; value?: unknown }) => (value === undefined ? providersApi.reset(key) : providersApi.set(key, value)),
    // Shown at once; a refusal puts the old value back. Secrets never hold a value here.
    onMutate: async ({ key, value }) => {
      await client.cancelQueries({ queryKey: providerKeys.settings })
      const before = client.getQueryData<ProviderSettings>(providerKeys.settings)
      if (before) {
        client.setQueryData<ProviderSettings>(providerKeys.settings, {
          ...before,
          settings: before.settings.map((entry) => {
            if (entry.key !== key) return entry
            if (entry.secret) return { ...entry, set: value !== undefined && value !== "", source: value === undefined ? "default" : "stored" }
            return value === undefined ? { ...entry, value: entry.default, source: "default" } : { ...entry, value, source: "stored" }
          }),
        })
      }
      return { before }
    },
    onError: (_error, _change, context) => {
      if (context?.before) client.setQueryData(providerKeys.settings, context.before)
    },
    onSuccess: (settings: ProviderSettings) => {
      client.setQueryData(providerKeys.settings, settings)
      void client.invalidateQueries({ queryKey: providerKeys.overview })
      void client.invalidateQueries({ queryKey: providerKeys.setup })
      void client.invalidateQueries({ queryKey: SERVICES_KEY })
    },
  })
}

export function useRefreshProviders() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => providersApi.refresh(),
    onSuccess: (overview: ProvidersOverview) => {
      client.setQueryData(providerKeys.overview, overview)
      void client.invalidateQueries({ queryKey: SERVICES_KEY })
    },
  })
}

export function useTestProvider() {
  return useMutation({ mutationFn: ({ kind, url }: { kind: ProviderTestKind; url?: string }) => providersApi.test(kind, url) })
}

export function useAssignOwner() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ source, person }: { source: string; person: string }) => providersApi.assignOwner(source, person),
    // The new owner shows at once; a refusal puts the old one back.
    onMutate: async ({ source, person }) => {
      await client.cancelQueries({ queryKey: providerKeys.overview })
      const before = client.getQueryData<ProvidersOverview>(providerKeys.overview)
      if (before) {
        client.setQueryData<ProvidersOverview>(providerKeys.overview, {
          ...before,
          providers: before.providers.map((p) => (p.id === source ? { ...p, ownerId: person || undefined } : p)),
        })
      }
      return { before }
    },
    onError: (_error, _change, context) => {
      if (context?.before) client.setQueryData(providerKeys.overview, context.before)
    },
    onSuccess: (overview: ProvidersOverview) => {
      client.setQueryData(providerKeys.overview, overview)
      void client.invalidateQueries({ queryKey: ["queue"] })
    },
  })
}
