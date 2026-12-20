/**
 * Instance settings for the admin area. A change shows at once and is
 * reconciled with the server's answer; a refusal puts the old value back.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { authKeys } from "@/hooks/use-auth"
import { INSTANCE_KEY } from "@/hooks/use-instance"
import { ADMIN_SETTINGS_KEY } from "@/hooks/use-playback-policy"
import { settingsApi, type SettingsList } from "@/lib/api/settings"

export function useAdminSettings(enabled = true) {
  return useQuery({ queryKey: ADMIN_SETTINGS_KEY, queryFn: ({ signal }) => settingsApi.list(signal), enabled })
}

/** Writes value into a settings list, as the server would. */
export function withValue(list: SettingsList | undefined, key: string, value: unknown): SettingsList | undefined {
  if (!list) return list
  return {
    ...list,
    settings: list.settings.map((entry) =>
      entry.key !== key ? entry : value === undefined ? { ...entry, value: entry.default, source: "default" } : { ...entry, value, source: "stored" }),
  }
}

/** Stores {key, value}; value undefined goes back to the default. */
export function useChangeSetting() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ key, value }: { key: string; value: unknown }) => settingsApi.change(key, value),
    onMutate: async ({ key, value }) => {
      await client.cancelQueries({ queryKey: ADMIN_SETTINGS_KEY })
      const before = client.getQueryData<SettingsList>(ADMIN_SETTINGS_KEY)
      client.setQueryData(ADMIN_SETTINGS_KEY, withValue(before, key, value))
      return { before }
    },
    onError: (error, _change, context) => {
      if (context?.before) client.setQueryData(ADMIN_SETTINGS_KEY, context.before)
      toast(error.message)
    },
    onSuccess: (data, { key }) => {
      client.setQueryData(ADMIN_SETTINGS_KEY, data)
      void client.invalidateQueries({ queryKey: INSTANCE_KEY })
      if (key.startsWith("roles.")) void client.invalidateQueries({ queryKey: authKeys.roles })
      if (key.startsWith("auth.") || key.startsWith("access.")) void client.invalidateQueries({ queryKey: authKeys.methods })
      if (key.startsWith("auth.reusable")) void client.invalidateQueries({ queryKey: authKeys.allInvitations })
    },
  })
}
