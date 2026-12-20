/**
 * What each role may do. Admin holds everything; Member and Guest are
 * configurable (roles.member, roles.guest) and protected permissions never
 * leave Admin. Guests have two more switches in the playback policy
 * (access.guestRequests, access.guestPlayback) that take away what the role
 * grants; they sit here, beside the grants they limit, so guest rights are
 * read and changed in one place.
 */
import { useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { authKeys, useRolePermissions, useRoles } from "@/hooks/use-auth"
import { PERMISSION_LABELS, ROLE_LABELS } from "@/lib/admin"
import type { RoleInfo, RolesView } from "@/lib/api/auth"
import { settingValue } from "@/lib/api/settings"
import { LiveSetting, SettingGroup } from "./SettingField"
import { Loading, useSettingsMap } from "./settings-sections"

/** Guest permissions a playback switch takes away while it is off. */
const GUEST_LIMITS: Record<string, string> = {
  "queue.request": "access.guestRequests",
  "playback.control": "access.guestPlayback",
  "playback.skip": "access.guestPlayback",
  "playback.volume": "access.guestPlayback",
}

export function RolesSection() {
  const roles = useRoles()
  const settings = useSettingsMap()
  const change = useRolePermissions()
  const client = useQueryClient()
  if (!roles.data) return <Loading query={roles} />
  const view = roles.data
  const columns = view.roles.filter((r) => r.role === "admin" || r.configurable)

  const toggle = (role: RoleInfo, permission: string, on: boolean) => {
    if (!role.setting) return
    const next = on ? [...role.permissions, permission] : role.permissions.filter((p) => p !== permission)
    const before = client.getQueryData<RolesView>(authKeys.roles)
    client.setQueryData<RolesView>(authKeys.roles, (current) => current && {
      ...current, roles: current.roles.map((r) => (r.role === role.role ? { ...r, permissions: next, custom: true } : r)),
    })
    change.mutate({ setting: role.setting, permissions: next }, {
      onError: (error) => { if (before) client.setQueryData(authKeys.roles, before); toast(error.message) },
    })
  }
  const reset = (role: RoleInfo) => {
    if (!role.setting) return
    change.mutate({ setting: role.setting, permissions: null }, { onError: (error) => { toast(error.message) } })
  }
  const limitOff = (permission: string) => {
    const key = GUEST_LIMITS[permission]
    const entry = key ? settings.byKey.get(key) : undefined
    return entry ? settingValue(entry) === false : false
  }
  const guestSwitches = ["access.guestRequests", "access.guestPlayback"].map((key) => settings.byKey.get(key)).filter((e) => e !== undefined)

  return (
    <div className="grid gap-10">
      <div className="overflow-x-auto">
        <table className="w-full min-w-[22rem] border-separate border-spacing-0 text-sm">
          <thead>
            <tr>
              <th scope="col" className="pb-3 text-left font-normal text-muted-foreground"><span className="sr-only">Permission</span></th>
              {columns.map((role) => (
                <th key={role.role} scope="col" className="w-16 pb-3 text-center font-medium sm:w-24">
                  <span className="grid justify-items-center gap-1">
                    {ROLE_LABELS[role.role]}
                    {role.custom && role.setting && (
                      <Button variant="link" size="xs" className="h-auto p-0 text-xs font-normal" disabled={change.isPending} onClick={() => reset(role)}>
                        Reset
                      </Button>
                    )}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {view.permissions.map(({ permission, description, protected: locked }) => (
              <tr key={permission} className="[&>td]:border-t [&>td]:border-border/40">
                <th scope="row" className="py-2.5 pr-4 text-left font-normal">
                  <span title={description}>{PERMISSION_LABELS[permission] ?? description ?? permission}</span>
                </th>
                {columns.map((role) => {
                  const held = role.role === "admin" || role.permissions.includes(permission)
                  const limited = role.role === "guest" && held && limitOff(permission)
                  const label = `${ROLE_LABELS[role.role]}: ${PERMISSION_LABELS[permission] ?? permission}`
                  return (
                    <td key={role.role} className="py-2.5 text-center">
                      <Checkbox
                        aria-label={limited ? `${label} (off in guest playback)` : label}
                        checked={held}
                        disabled={role.role === "admin" || locked || !role.setting || !settings.manage}
                        onCheckedChange={(on) => toggle(role, permission, on === true)}
                        className={limited ? "mx-auto opacity-40" : "mx-auto"}
                      />
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {guestSwitches.length > 0 && (
        <SettingGroup title="Guests">
          {guestSwitches.map((entry) => <LiveSetting key={entry.key} entry={entry} save={settings.save} disabled={!settings.manage} />)}
        </SettingGroup>
      )}
    </div>
  )
}
