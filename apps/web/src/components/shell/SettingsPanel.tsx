/** Settings sections opened from the gear beside your name. */
import { NativeSelect } from "@/components/ui/native-select"
import { MUSIC_APPS, isMusicApp } from "@/lib/music-links"
import { Tabs } from "@base-ui/react/tabs"
import { cn } from "cn"
import { useRef, useState, type ReactNode } from "react"
import { toast } from "sonner"
import { ServiceIcon } from "@/components/brand/service-icon"
import { DevConsole, DevStatus, useDevConsole } from "@/components/dev/DevTools"
import { PanelDialog } from "./PanelDialog"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { useAccountSettings, useClaimAccount, useQueueQuery, useSetAccount } from "@/hooks/use-server"
import type { AccountSettings, MusicAccount } from "@/lib/api/types"
import { sourceName } from "@/lib/format"
import { prompt } from "@/lib/prompt"
import type { Placement } from "@/lib/settings"
import { useIdentity } from "@/providers/identity"
import { useSettings } from "@/providers/settings"
import { adminSections } from "@/lib/admin"

const PLACEMENTS: { value: Placement; label: string }[] = [
  { value: "end", label: "End of my line" },
  { value: "start", label: "Next in my line" },
]

export function SettingsDialog() {
  const { identity, panel, setPanel } = useIdentity()
  const developer = useSettings().settings.developer
  const [chosen, setTab] = useState("preferences")
  const tab = chosen === "developer" && !developer ? "preferences" : chosen
  const open = panel === "settings"
  // The Developer tab is the console itself, so it takes the whole panel.
  const devConsole = useDevConsole(open && tab === "developer")
  const admin = adminSections(identity).length > 0
  const actions = tab === "developer"
    ? <DevStatus store={devConsole.store} stats={devConsole.stats.data} />
    : admin ? <Button variant="glass" onClick={() => setPanel("admin")}>Admin</Button> : undefined
  return (
    <PanelDialog open={open} onOpenChange={(next) => setPanel(next ? "settings" : null)} title={<DeveloperUnlock>Settings</DeveloperUnlock>}
      layout={tab === "developer" ? "fill" : "column"} actions={actions}>
      <SettingsPanel tab={tab} onTab={setTab} devConsole={devConsole} />
    </PanelDialog>
  )
}

const tabClass = "rounded-full px-3 py-2 text-sm whitespace-nowrap text-muted-foreground data-active:bg-foreground/10 data-active:text-foreground focus-visible:outline-2 focus-visible:outline-ring"

/** Taps it takes on the Settings title to switch developer mode. */
const UNLOCK_TAPS = 7

/** The Settings title: tap it seven times in quick succession to switch developer mode on or off. */
function DeveloperUnlock({ children }: { children: ReactNode }) {
  const { settings, update } = useSettings()
  const taps = useRef({ count: 0, at: 0 })
  const tap = () => {
    const now = performance.now()
    taps.current = { count: now - taps.current.at < 600 ? taps.current.count + 1 : 1, at: now }
    if (taps.current.count < UNLOCK_TAPS) return
    taps.current.count = 0
    const developer = !settings.developer
    update({ developer })
    toast(developer ? "Developer mode on" : "Developer mode off")
  }
  // A hidden switch, not a control: the title stays a heading for everyone else.
  return <span onPointerUp={tap} className="select-none">{children}</span>
}

export function SettingsPanel({ tab, onTab, devConsole }: { tab: string; onTab: (tab: string) => void; devConsole: ReturnType<typeof useDevConsole> }) {
  const accounts = useQueueQuery().data?.accounts ?? []
  const developer = useSettings().settings.developer
  const fill = tab === "developer"
  return (
    <Tabs.Root value={tab} onValueChange={(next) => onTab(String(next))} className={fill ? "flex min-h-0 w-full flex-1 flex-col gap-4" : "grid gap-6"}>
      <div className={cn(fill && "mx-auto w-full max-w-[84rem] px-5 sm:px-10")}>
      <Tabs.List aria-label="Settings sections" className="flex w-fit max-w-full flex-wrap gap-1 rounded-3xl bg-foreground/6 p-1">
        <Tabs.Tab value="preferences" className={tabClass}>Preferences</Tabs.Tab>
        {accounts.length > 0 && <Tabs.Tab value="accounts" className={tabClass}>Music accounts</Tabs.Tab>}
        {developer && <Tabs.Tab value="developer" className={tabClass}>Developer</Tabs.Tab>}
      </Tabs.List>
      </div>
      <Tabs.Panel value="preferences"><Preferences /></Tabs.Panel>
      {accounts.length > 0 && (
        <Tabs.Panel value="accounts">
          <ul className="grid max-w-lg gap-2">
            {accounts.map((account) => <AccountRow key={account.source} account={account} />)}
          </ul>
        </Tabs.Panel>
      )}
      {developer && <Tabs.Panel value="developer" className="flex min-h-0 flex-1">{fill && <DevConsole {...devConsole} />}</Tabs.Panel>}
    </Tabs.Root>
  )
}

function Preferences() {
  const { settings, update } = useSettings()
  return (
    <div className="grid max-w-lg content-start gap-5">
      <div className="grid gap-2">
        <p id="setting-placement" className="text-sm font-medium">New requests go</p>
        <ToggleGroup
          aria-labelledby="setting-placement"
          value={[settings.placement]}
          onValueChange={(next) => { const value = PLACEMENTS.find((p) => p.value === next[0]); if (value) update({ placement: value.value }) }}
          className="w-full rounded-full bg-foreground/6 p-0.5"
        >
          {PLACEMENTS.map((p) => (
            <ToggleGroupItem key={p.value} value={p.value} variant="filter" size="sm" className="flex-1">{p.label}</ToggleGroupItem>
          ))}
        </ToggleGroup>
      </div>

      <label className="flex items-start justify-between gap-4">
        <span className="grid gap-0.5">
          <span id="setting-app" className="text-sm font-medium">Open music in</span>
          <span id="setting-app-hint" className="text-xs text-muted-foreground">Click a title, artist or album to open it there.</span>
        </span>
        <NativeSelect className="w-44 shrink-0" aria-labelledby="setting-app" aria-describedby="setting-app-hint" value={settings.musicApp}
          onChange={(event) => { const value = event.target.value; if (isMusicApp(value)) update({ musicApp: value }) }}>
          {MUSIC_APPS.map((app) => <option key={app.value} value={app.value}>{app.label}</option>)}
        </NativeSelect>
      </label>

      <label className="flex items-start justify-between gap-4">
        <span className="grid gap-0.5">
          <span id="setting-colours" className="text-sm font-medium">Colours from the cover</span>
          <span id="setting-colours-hint" className="text-xs text-muted-foreground">Tint the room and controls with the playing artwork.</span>
        </span>
        <Switch className="mt-0.5" aria-labelledby="setting-colours" aria-describedby="setting-colours-hint" checked={settings.artworkColours} onCheckedChange={(on) => update({ artworkColours: on })} />
      </label>

      <label className="flex items-start justify-between gap-4">
        <span className="grid gap-0.5">
          <span id="setting-motion" className="text-sm font-medium">Reduce motion</span>
          <span id="setting-motion-hint" className="text-xs text-muted-foreground">Colour changes and animations happen instantly.</span>
        </span>
        <Switch className="mt-0.5" aria-labelledby="setting-motion" aria-describedby="setting-motion-hint" checked={settings.motion === "reduce"} onCheckedChange={(on) => update({ motion: on ? "reduce" : "system" })} />
      </label>
    </div>
  )
}

function AccountRow({ account }: { account: MusicAccount }) {
  const { identity, withName } = useIdentity()
  const setAccount = useSetAccount()
  const claim = useClaimAccount()
  const id = `account-${account.source}`
  const name = sourceName(account.source)
  const owned = account.ownerId !== ""
  const mine = owned && account.ownerId === identity?.id
  const pending = setAccount.isPending || claim.isPending
  const owner = mine ? "You" : owned ? account.owner || "Someone" : "No owner"
  const detail = !account.enabled && account.waiting > 0 ? `${owner} · ${account.waiting} waiting` : owner

  const take = () => withName(() => claim.mutate({ source: account.source, claim: true }, { onError: (error) => toast(error.message) }))
  const letGo = async () => {
    await prompt.confirm({
      title: `Let ${name} go?`,
      description: "It switches off, and anyone can claim it.",
      confirm: "Let go",
      destructive: true,
      action: () => claim.mutateAsync({ source: account.source, claim: false }),
    })
  }

  return (
    <li className="grid grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-3 py-2">
      <ServiceIcon service={account.source} className={account.enabled ? "size-5" : "size-5 opacity-50"} />
      <span className="min-w-0">
        <span id={id} className="block truncate text-sm font-medium">{name}</span>
        <span id={`${id}-owner`} className={account.enabled || !account.waiting ? "block truncate text-xs text-muted-foreground" : "block truncate text-xs text-warning"}>{detail}</span>
      </span>
      {owned ? (
        <span className="flex items-center gap-2">
          {mine && <Button variant="ghost" size="xs" disabled={pending} onClick={() => void letGo()} aria-describedby={id}>Let go</Button>}
          <Switch
            aria-labelledby={id}
            aria-describedby={`${id}-owner`}
            checked={account.enabled}
            disabled={pending || (account.ownerOnly && !mine)}
            onCheckedChange={(on) => withName(() => setAccount.mutate({ source: account.source, enabled: on }, { onError: (error) => toast(error.message) }))}
          />
        </span>
      ) : (
        <Button variant="outline" size="sm" disabled={pending} onClick={take} aria-describedby={id}>Claim</Button>
      )}
      {mine && <AccountOptions account={account} />}
    </li>
  )
}

/** The owner's settings for their account. */
function AccountOptions({ account }: { account: MusicAccount }) {
  const save = useAccountSettings()
  const id = `account-${account.source}-options`
  const current: AccountSettings = { schedule: account.schedule, offAt: account.offAt, waiting: account.whileOff, ownerOnly: account.ownerOnly }
  const change = (next: Partial<AccountSettings>) =>
    save.mutate({ source: account.source, settings: { ...current, ...next } }, { onError: (error) => toast(error.message) })
  const row = "flex items-center justify-between gap-4"
  return (
    <div role="group" aria-label={`${sourceName(account.source)} settings`} className="col-span-3 grid gap-2.5 rounded-2xl bg-foreground/5 p-3 pl-11">
      <label className={row}>
        <span id={`${id}-on`} className="text-sm">Switch on</span>
        <NativeSelect className="w-40" aria-labelledby={`${id}-on`} disabled={save.isPending} value={account.schedule}
          onChange={(event) => change({ schedule: event.target.value === "weekdays" ? "weekdays" : "" })}>
          <option value="">By hand</option>
          <option value="weekdays">Every weekday</option>
        </NativeSelect>
      </label>
      <label className={row}>
        <span id={`${id}-off`} className="text-sm">Switch off at</span>
        <input type="time" aria-labelledby={`${id}-off`} disabled={save.isPending} defaultValue={account.offAt} key={account.offAt}
          onBlur={(event) => { if (event.target.value !== account.offAt) change({ offAt: event.target.value }) }}
          className="h-9 w-40 rounded-full border border-input bg-transparent px-3 text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 [color-scheme:dark]" />
      </label>
      <label className={row}>
        <span id={`${id}-waiting`} className="text-sm">While off</span>
        <NativeSelect className="w-40" aria-labelledby={`${id}-waiting`} disabled={save.isPending} value={account.whileOff}
          onChange={(event) => { const value = event.target.value; if (value === "fallback" || value === "hold" || value === "skip") change({ waiting: value }) }}>
          <option value="fallback">Play a match</option>
          <option value="hold">Hold</option>
          <option value="skip">Skip</option>
        </NativeSelect>
      </label>
      <label className={row}>
        <span id={`${id}-who`} className="text-sm">Who can switch it</span>
        <NativeSelect className="w-40" aria-labelledby={`${id}-who`} disabled={save.isPending} value={account.ownerOnly ? "owner" : "anyone"}
          onChange={(event) => change({ ownerOnly: event.target.value === "owner" })}>
          <option value="anyone">Anyone</option>
          <option value="owner">Only me</option>
        </NativeSelect>
      </label>
    </div>
  )
}
