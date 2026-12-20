import { RecordingConfirmationProvider } from "@/providers/recording-confirmation"
import { SettingsProvider } from "@/providers/settings"
import { DEFAULT_SETTINGS, type Settings } from "@/lib/settings"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { render, type RenderOptions } from "@testing-library/react"
import { LazyMotion, domMax } from "motion/react"
import type { ReactElement, ReactNode } from "react"
import { PromptHost } from "@/components/ui/prompt-host"
import { Toaster } from "@/components/ui/sonner"
import type { Identity } from "@/lib/api/types"
import { IdentityProvider } from "@/providers/identity"

export function testClient(): QueryClient {
  return new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false } } })
}

export function Providers({ children, client, identity = null, settings = {} }: { children: ReactNode; client: QueryClient; identity?: Identity | null; settings?: Partial<Settings> }) {
  // Tests run with motion reduced (instant animations) unless they ask otherwise.
  return (
    <QueryClientProvider client={client}>
      <SettingsProvider initial={{ ...DEFAULT_SETTINGS, motion: "reduce", ...settings }}>
        <LazyMotion features={domMax}>
          <IdentityProvider initial={identity}>
            <RecordingConfirmationProvider>{children}</RecordingConfirmationProvider>
            <PromptHost />
            <Toaster />
          </IdentityProvider>
        </LazyMotion>
      </SettingsProvider>
    </QueryClientProvider>
  )
}

export function renderWith(
  ui: ReactElement,
  { client = testClient(), identity = null, settings = {}, ...options }: { client?: QueryClient; identity?: Identity | null; settings?: Partial<Settings> } & RenderOptions = {},
) {
  return { client, ...render(ui, { wrapper: ({ children }) => <Providers client={client} identity={identity} settings={settings}>{children}</Providers>, ...options }) }
}
