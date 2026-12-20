/**
 * Music services: the player, each streaming service and who owns its
 * account, the custom catalogue, and the metadata services. Every setting is a
 * provider setting (/api/admin/providers/settings); secrets are write-only and
 * settings read at startup say when they need a restart.
 */
import { ArrowClockwiseIcon } from "@phosphor-icons/react"
import { useMemo, useState } from "react"
import { toast } from "sonner"
import { ServiceIcon } from "@/components/brand/service-icon"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { NativeSelect } from "@/components/ui/native-select"
import { usePeople } from "@/hooks/use-auth"
import { useAssignOwner, useProviderSettings, useProvidersOverview, useRefreshProviders, useSetProviderSetting, useTestProvider } from "@/hooks/use-providers"
import { can } from "@/lib/admin"
import type { ProviderStatus, ProviderTestKind } from "@/lib/api/providers"
import { parseSettingEntry, settingValue, type SettingEntry } from "@/lib/api/settings"
import { useIdentity } from "@/providers/identity"
import { LiveSetting, SettingGroup } from "./SettingField"
import { Loading } from "./settings-sections"

export const REASONS: Record<string, string> = {
  off: "Off",
  not_installed: "Not installed on the player",
  not_configured: "Not set up",
  unauthenticated: "Signed out on the player",
  account_off: "Owner switched it off",
  unreachable: "Can’t be reached",
  no_owner: "No owner",
  restart: "Restart needed",
}

export function ServicesSection() {
  const overview = useProvidersOverview()
  const settings = useProviderSettings()
  const refresh = useRefreshProviders()
  const change = useSetProviderSetting()
  const byKey = useMemo(() => new Map((settings.data?.settings ?? []).map((raw) => {
    const entry = parseSettingEntry(raw)
    return [entry.key, entry] as const
  })), [settings.data])
  if (!overview.data) return <Loading query={overview} />
  if (!settings.data) return <Loading query={settings} />
  const save = (key: string, value: unknown) => change.mutate({ key, value }, { onError: (error) => { toast(error.message) } })
  const live = (keys: string[]) => keys.map((key) => byKey.get(key)).filter((e): e is SettingEntry => e !== undefined)
    .map((entry) => <LiveSetting key={entry.key} entry={entry} save={save} />)
  const { providers, player } = overview.data
  const streams = providers.filter((p) => p.kind === "stream")
  const catalogue = providers.find((p) => p.kind === "catalogue")
  const metadata = providers.filter((p) => p.kind === "metadata")
  const restart = [...byKey.values()].some((entry) => entry.pendingRestart)
  const catalogueEntry = byKey.get("catalogue.enabled")
  const catalogueOn = catalogueEntry ? settingValue(catalogueEntry) === true : false

  return (
    <div className="grid max-w-2xl gap-10">
      <div className="flex items-center justify-between gap-3">
        {restart ? <p role="status" className="text-sm text-warning">Restart Fair Play to apply some changes.</p> : <span />}
        <Button variant="outline" size="sm" disabled={refresh.isPending} onClick={() => refresh.mutate(undefined, { onError: (error) => { toast(error.message) } })}>
          <ArrowClockwiseIcon aria-hidden="true" className={refresh.isPending ? "animate-spin motion-reduce:animate-none" : undefined} />
          Check again
        </Button>
      </div>

      <SettingGroup title="Player" actions={<TestButton kind="volumio" />}>
        <p className="text-sm">
          {player.connected ? "Connected" : "Not connected"}
          {player.sources.length > 0 && <span className="text-muted-foreground">, {player.sources.length} music sources</span>}
          {player.sourcesError && <span className="block text-xs text-warning">{player.sourcesError}</span>}
        </p>
        {live(["player.volumioUrl", "player.volumioSocketUrl", "host.features"])}
      </SettingGroup>

      <SettingGroup title="Streaming">
        <ul className="grid gap-3">
          {streams.map((provider) => <StreamRow key={provider.id} provider={provider} byKey={byKey} save={save} />)}
        </ul>
      </SettingGroup>

      <SettingGroup title="Catalogue" actions={catalogueOn && <TestButton kind="catalogue" />}>
        {catalogue && catalogueOn && <Status provider={catalogue} />}
        {live(["catalogue.enabled"])}
        {catalogueOn && live(["catalogue.name", "catalogue.service", "catalogue.icon", "catalogue.origin", "catalogue.collection",
          "catalogue.collectionId", "catalogue.fields", "catalogue.refresh", "catalogue.maxRecords", "catalogue.allowPrivate"])}
      </SettingGroup>

      <SettingGroup title="Genres and matching">
        {metadata.map((provider) => {
          const prefix = `metadata.${provider.id}.`
          const keys = [...byKey.keys()].filter((key) => key.startsWith(prefix))
          const toggle = byKey.get(prefix + "enabled")
          const on = toggle ? settingValue(toggle) !== false : true
          return (
            <div key={provider.id} className="grid gap-4 rounded-3xl bg-foreground/5 p-4">
              <Status provider={provider} />
              {live(on ? keys : keys.filter((key) => key.endsWith(".enabled")))}
            </div>
          )
        })}
        {live(["library.autoTag", "library.matchSources", "library.syncEvery"])}
      </SettingGroup>
    </div>
  )
}

function Status({ provider }: { provider: ProviderStatus }) {
  const reason = provider.reason ? REASONS[provider.reason] ?? provider.reason : ""
  return (
    <span className="flex items-center gap-2 text-sm">
      <span className="font-medium">{provider.name}</span>
      {provider.available ? <Badge variant="secondary">Available</Badge> : reason && <Badge variant="outline">{reason}</Badge>}
      {provider.status?.state === "failing" && provider.status.lastError && (
        <span className="truncate text-xs text-warning" title={provider.status.lastError}>{provider.status.lastError}</span>
      )}
    </span>
  )
}

export function StreamRow({ provider, byKey, save }: { provider: ProviderStatus; byKey: Map<string, SettingEntry>; save: (key: string, value: unknown) => void }) {
  const key = (field: string) => `services.${provider.id}.${field}`
  const enabled = byKey.get(key("enabled"))
  const account = byKey.get(key("account"))
  const claim = byKey.get(key("claim"))
  const personal = account ? settingValue(account) === "personal" : false
  const on = enabled ? settingValue(enabled) !== false : provider.enabled
  return (
    <li className="grid gap-4 rounded-3xl bg-foreground/5 p-4">
      <span className="flex items-center gap-3">
        <ServiceIcon service={provider.id} className={provider.available ? "size-5" : "size-5 opacity-50"} />
        <Status provider={provider} />
      </span>
      {enabled && <LiveSetting entry={{ ...enabled, label: "On" }} save={save} />}
      {on && account && <LiveSetting entry={{ ...account, label: "Account" }} save={save} />}
      {on && personal && claim && <LiveSetting entry={{ ...claim, label: "Who can claim it" }} save={save} />}
      {on && personal && <OwnerPicker provider={provider} />}
    </li>
  )
}

/** Gives a personal account to someone, or to nobody. */
export function OwnerPicker({ provider, label = "Owner" }: { provider: ProviderStatus; label?: string }) {
  const { identity } = useIdentity()
  const managePeople = can(identity, "people.manage")
  const people = usePeople({ status: "active", perPage: 200 })
  const assign = useAssignOwner()
  const id = `owner-${provider.id}`
  const choices = managePeople ? people.data?.items ?? [] : []
  const owner = provider.ownerId ?? ""
  // The owner always shows, even before the list arrives or when it can't be read.
  const options = owner && !choices.some((p) => p.id === owner) ? [{ id: owner, name: provider.owner || "Owner" }, ...choices] : choices
  return (
    <div className="flex items-center justify-between gap-4">
      <label htmlFor={id} className="text-sm font-medium">{label}</label>
      <span className="flex items-center gap-1">
        <NativeSelect id={id} className="w-52" value={owner} disabled={!managePeople}
          onChange={(event) => assign.mutate({ source: provider.id, person: event.target.value }, { onError: (error) => { toast(error.message) } })}>
          <option value="">Nobody</option>
          {options.map((person) => <option key={person.id} value={person.id}>{person.name}</option>)}
        </NativeSelect>
        <span aria-hidden="true" className="size-8 shrink-0" />
      </span>
    </div>
  )
}

export function TestButton({ kind }: { kind: ProviderTestKind }) {
  const test = useTestProvider()
  const [result, setResult] = useState<string>("")
  const run = () => {
    setResult("")
    test.mutate({ kind }, {
      onSuccess: (outcome) => setResult(outcome.ok
        ? kind === "catalogue" && outcome.recordings !== undefined ? `Works, ${outcome.recordings} recordings` : "Works"
        : outcome.error || "Didn’t work"),
      onError: (error) => setResult(error.message),
    })
  }
  return (
    <span className="flex items-center gap-3">
      {result && <span role="status" className="text-xs text-muted-foreground">{result}</span>}
      <Button variant="outline" size="sm" disabled={test.isPending} onClick={run}>{test.isPending ? "Testing…" : "Test"}</Button>
    </span>
  )
}
