/**
 * Setup's music steps (/api/admin/setup/providers): the player, the
 * streaming services, personal account owners, the catalogue and the
 * metadata services. Each change saves itself, as in the admin area.
 */
import { useMemo, useState } from "react"
import { toast } from "sonner"
import { useProviderSettings, useProviderSetup, useProvidersOverview, useSetProviderSetting } from "@/hooks/use-providers"
import type { ProviderSetupStep } from "@/lib/api/providers"
import { parseSettingEntry, type SettingEntry } from "@/lib/api/settings"
import { LiveSetting } from "./SettingField"
import { OwnerPicker, REASONS, StreamRow, TestButton } from "./ServicesSection"

const PROBLEMS: Record<string, string> = { ...REASONS, no_service: "No service on" }

const STATE_LABELS: Record<ProviderSetupStep["state"], string> = { done: "Done", todo: "Required", attention: "Needs attention", skipped: "Optional" }

export function ProviderSteps() {
  const setup = useProviderSetup()
  const settings = useProviderSettings()
  const overview = useProvidersOverview()
  const change = useSetProviderSetting()
  const [open, setOpen] = useState("")
  const byKey = useMemo(() => new Map((settings.data?.settings ?? []).map((raw) => {
    const entry = parseSettingEntry(raw)
    return [entry.key, entry] as const
  })), [settings.data])
  if (!setup.data || !settings.data) return null
  const save = (key: string, value: unknown) => change.mutate({ key, value }, { onError: (error) => { toast(error.message) } })
  const providers = overview.data?.providers ?? []
  const personal = providers.filter((p) => p.kind === "stream" && p.account === "personal" && p.enabled)

  const body = (step: ProviderSetupStep) => {
    if (step.id === "services") {
      return <ul className="grid gap-3">{providers.filter((p) => p.kind === "stream").map((p) => <StreamRow key={p.id} provider={p} byKey={byKey} save={save} />)}</ul>
    }
    if (step.id === "accounts") {
      return personal.length
        ? <div className="grid gap-4">{personal.map((p) => <OwnerPicker key={p.id} provider={p} label={p.name} />)}</div>
        : <p className="text-sm text-muted-foreground">No personal accounts</p>
    }
    return step.settings.map((key) => byKey.get(key)).filter((e): e is SettingEntry => e !== undefined)
      .map((entry) => <LiveSetting key={entry.key} entry={entry} save={save} />)
  }

  return (
    <ol aria-label="Music" className="grid gap-3">
      {setup.data.map((step) => {
        const expanded = open === step.id
        return (
          <li key={step.id} className="grid gap-4 rounded-3xl bg-foreground/6 p-4">
            <button type="button" aria-expanded={expanded} onClick={() => setOpen(expanded ? "" : step.id)}
              className="flex items-center justify-between gap-3 text-left outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
              <span className="font-medium">{step.title}</span>
              <span className={step.state === "attention" ? "text-sm text-warning" : "text-sm text-muted-foreground"}>
                {!step.done && step.problem ? PROBLEMS[step.problem] ?? STATE_LABELS[step.state] : STATE_LABELS[step.state]}
              </span>
            </button>
            {expanded && (
              <div className="grid gap-5">
                {body(step)}
                {step.test && <div className="justify-self-end"><TestButton kind={step.test} /></div>}
              </div>
            )}
          </li>
        )
      })}
    </ol>
  )
}
