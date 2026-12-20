/**
 * The admin area: one panel with a section per job, each shown only to
 * people with a permission that opens it (lib/admin.ts). The server checks
 * every request again; hiding a section is a courtesy, not the control.
 */
import { Tabs } from "@base-ui/react/tabs"
import { useState } from "react"
import { PanelDialog } from "@/components/shell/PanelDialog"
import { adminSections, type AdminSection } from "@/lib/admin"
import { useIdentity } from "@/providers/identity"
import { InvitationsSection } from "./InvitationsSection"
import { PeopleSection } from "./PeopleSection"
import { RolesSection } from "./RolesSection"
import { ServicesSection } from "./ServicesSection"
import { DataSection, GeneralSection, PlaybackSection, SignInSection } from "./settings-sections"

const tabClass = "rounded-full px-3 py-2 text-sm whitespace-nowrap text-muted-foreground data-active:bg-foreground/10 data-active:text-foreground focus-visible:outline-2 focus-visible:outline-ring"

const PANELS: Record<AdminSection, () => React.ReactElement> = {
  general: GeneralSection,
  people: PeopleSection,
  roles: RolesSection,
  invitations: InvitationsSection,
  "sign-in": SignInSection,
  services: ServicesSection,
  playback: PlaybackSection,
  data: DataSection,
}

export function AdminDialog() {
  const { identity, panel, setPanel } = useIdentity()
  const sections = adminSections(identity)
  const [chosen, setChosen] = useState<AdminSection>("general")
  const open = panel === "admin" && sections.length > 0
  const tab = sections.some((s) => s.id === chosen) ? chosen : sections[0]?.id
  return (
    <PanelDialog open={open} onOpenChange={(next) => setPanel(next ? "admin" : null)} title="Admin"
      returnFocus={() => document.getElementById("settings-trigger")}>
      {open && tab && (
        <Tabs.Root value={tab} onValueChange={(next) => setChosen(next as AdminSection)} className="grid gap-7">
          <Tabs.List aria-label="Admin sections" className="flex w-fit max-w-full flex-wrap gap-1 rounded-3xl bg-foreground/6 p-1">
            {sections.map((s) => <Tabs.Tab key={s.id} value={s.id} className={tabClass}>{s.label}</Tabs.Tab>)}
          </Tabs.List>
          {sections.map((s) => {
            const Panel = PANELS[s.id]
            return <Tabs.Panel key={s.id} value={s.id}>{tab === s.id && <Panel />}</Tabs.Panel>
          })}
        </Tabs.Root>
      )}
    </PanelDialog>
  )
}
