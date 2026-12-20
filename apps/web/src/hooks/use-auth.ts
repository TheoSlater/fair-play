/**
 * Query hooks for sign-in, invitations and setup, and for the admin people,
 * invitation and role screens (lib/api/auth.ts).
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { admin, auth, type InvitationBody, type InvitationState, type PeopleQuery } from "@/lib/api/auth"
import type { Role } from "@/lib/api/types"

export const authKeys = {
  methods: ["auth-methods"] as const,
  invitation: (token: string) => ["invitation", token] as const,
  setup: ["setup"] as const,
  people: (query: PeopleQuery) => ["admin-people", query] as const,
  allPeople: ["admin-people"] as const,
  roles: ["admin-roles"] as const,
  invitations: (state?: InvitationState) => ["admin-invitations", state ?? "all"] as const,
  allInvitations: ["admin-invitations"] as const,
}

export function useAuthMethods() {
  return useQuery({ queryKey: authKeys.methods, queryFn: ({ signal }) => auth.methods(signal), staleTime: 60_000 })
}

export function useInvitationPreview(token: string) {
  return useQuery({ queryKey: authKeys.invitation(token), queryFn: ({ signal }) => auth.invitation(token, signal), enabled: token !== "", retry: false })
}

export function useSetupState() {
  return useQuery({ queryKey: authKeys.setup, queryFn: ({ signal }) => auth.setup(signal) })
}

// ---------------------------------------------------------------- admin

export function usePeople(query: PeopleQuery = {}) {
  return useQuery({ queryKey: authKeys.people(query), queryFn: ({ signal }) => admin.people(query, signal) })
}

export function useRoles() {
  return useQuery({ queryKey: authKeys.roles, queryFn: ({ signal }) => admin.roles(signal) })
}

export function useInvitations(state?: InvitationState) {
  return useQuery({ queryKey: authKeys.invitations(state), queryFn: ({ signal }) => admin.invitations(state, signal) })
}

/** Every people action, each refreshing the list when it lands. */
export function usePeopleActions() {
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: authKeys.allPeople })
  return {
    assignRole: useMutation({ mutationFn: ({ id, role }: { id: string; role: Role }) => admin.assignRole(id, role), onSuccess: refresh }),
    suspend: useMutation({ mutationFn: (id: string) => admin.suspend(id), onSuccess: refresh }),
    reactivate: useMutation({ mutationFn: (id: string) => admin.reactivate(id), onSuccess: refresh }),
    revokeSessions: useMutation({ mutationFn: (id: string) => admin.revokeSessions(id), onSuccess: refresh }),
    remove: useMutation({ mutationFn: ({ id, confirm }: { id: string; confirm: string }) => admin.remove(id, confirm), onSuccess: refresh }),
    passwordLink: useMutation({ mutationFn: (id: string) => admin.passwordLink(id) }),
  }
}

export function useInvitationActions() {
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: authKeys.allInvitations })
  return {
    invite: useMutation({ mutationFn: (body: InvitationBody) => admin.invite(body), onSuccess: refresh }),
    revoke: useMutation({ mutationFn: (id: string) => admin.revokeInvitation(id), onSuccess: refresh }),
  }
}

export function useRolePermissions() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ setting, permissions }: { setting: string; permissions: string[] | null }) => admin.setRolePermissions(setting, permissions),
    onSuccess: () => client.invalidateQueries({ queryKey: authKeys.roles }),
  })
}
