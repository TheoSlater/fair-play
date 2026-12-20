import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useRef, useState } from "react"
import { toast } from "sonner"
import { LIVE_KEY, OFFICE_LIKES_KEY, VOTES_KEY, useLiveConnected } from "@/hooks/use-live-state"
import { api } from "@/lib/api/endpoints"
import { isRecord } from "@/lib/api/parse"
import type { OfficeLike } from "@/lib/api/types"
import { useIdentity } from "@/providers/identity"

type LikeTarget = { key: string; title: string }
const PENDING_LIKE = "fair-play-pending-like"
const trackKey = (key: string) => [...OFFICE_LIKES_KEY, "track", key] as const
const mineKey = (id?: string) => [...OFFICE_LIKES_KEY, "mine", id] as const

function readPendingLike(): LikeTarget | null {
  try {
    const value: unknown = JSON.parse(sessionStorage.getItem(PENDING_LIKE) ?? "null")
    if (isRecord(value) && typeof value.key === "string" && /^[a-f0-9]{64}$/.test(value.key) &&
        typeof value.title === "string" && typeof value.expires === "number" &&
        Number.isFinite(value.expires) && value.expires > Date.now()) {
      return { key: value.key, title: value.title }
    }
  } catch {
    // A blocked or stale session does not affect ordinary likes.
  }
  return null
}

export function useOfficeLikes(currentKey: string) {
  const { identity, panel, setPanel, signIn, signingIn, setJoinOpen } = useIdentity()
  const client = useQueryClient()
  const live = useLiveConnected()
  const voter = identity && !identity.guest ? identity : null
  const pending = useRef(new Map<string, boolean>())
  const [optimistic, setOptimistic] = useState<ReadonlyMap<string, boolean>>(() => new Map())
  const [prompt, setPrompt] = useState<LikeTarget | null>(null)
  const [resumed, setResumed] = useState(readPendingLike)
  const [fromLibrary, setFromLibrary] = useState(false)
  const confirmation = voter ? resumed : null
  const refetchInterval = live ? false : 6000
  const staleTime = live ? Infinity : 0

  const votes = useQuery<Awaited<ReturnType<typeof api.votes>>>({ queryKey: VOTES_KEY, enabled: false }).data
  const current = useQuery({
    queryKey: trackKey(currentKey),
    queryFn: ({ signal }) => api.officeLike(currentKey, signal),
    enabled: !!currentKey,
    staleTime,
    refetchInterval,
  })
  const mine = useQuery({
    queryKey: mineKey(voter?.id),
    queryFn: ({ signal }) => api.myLikes(signal),
    enabled: !!voter && (!!currentKey || panel === "library" || !!confirmation),
    staleTime,
    refetchInterval,
  })

  const updatePublic = async (item: OfficeLike) => {
    await client.cancelQueries({ queryKey: trackKey(item.key) })
    client.setQueryData(trackKey(item.key), item)
  }

  const vote = useMutation({
    mutationFn: ({ key, liked }: { key: string; liked: boolean; person: string }) => api.setLike(key, liked),
    onSuccess: async (item, { liked, person }) => {
      await client.cancelQueries({ queryKey: mineKey(person) })
      client.setQueryData<string[]>(mineKey(person), (previous = []) =>
        liked ? [...new Set([...previous, item.key])] : previous.filter((key) => key !== item.key))
      if (!live || !votes) await updatePublic(item)
    },
  })

  function clearConfirmation() {
    setResumed(null)
    try { sessionStorage.removeItem(PENDING_LIKE) } catch { /* Storage may be blocked. */ }
  }

  async function saveVote(target: LikeTarget, liked: boolean) {
    if (!voter) return
    const scopedKey = voter.id + ":" + target.key
    const saving = pending.current.has(scopedKey)
    pending.current.set(scopedKey, liked)
    setOptimistic(new Map(pending.current))
    if (saving) return
    let intended = liked
    try {
      // One write at a time per track. A click during the write updates the
      // visible heart immediately and replaces the next intent.
      while (true) {
        try {
          await vote.mutateAsync({ key: target.key, liked: intended, person: voter.id })
          if (confirmation?.key === target.key && intended) clearConfirmation()
        } catch (error) {
          if (pending.current.get(scopedKey) === intended) {
            toast(error instanceof Error ? error.message : "Couldn’t save your like.")
            void client.invalidateQueries({ queryKey: mineKey(voter.id) })
          }
        }
        const latest = pending.current.get(scopedKey)
        if (latest === undefined || latest === intended) break
        intended = latest
      }
    } finally {
      pending.current.delete(scopedKey)
      setOptimistic(new Map(pending.current))
      if (!client.getQueryData(LIVE_KEY)) void client.invalidateQueries({ queryKey: VOTES_KEY })
    }
  }

  const committedLike = (key: string) => mine.data?.includes(key) ?? (!!voter && !!votes?.votes[key]?.people.includes(voter.id))
  const isLiked = (key: string) => optimistic.get(voter?.id + ":" + key) ?? committedLike(key)
  const countFor = (key: string, count: number) => {
    const people = live && votes ? votes.votes[key]?.people ?? [] : undefined
    const counted = people && voter ? people.includes(voter.id) : committedLike(key)
    return Math.max(0, (people?.length ?? count) + Number(isLiked(key)) - Number(counted))
  }

  function toggle(target: LikeTarget) {
    if (!voter) {
      setPrompt(target)
      setFromLibrary(panel === "library")
      setPanel("like-sign-in")
    } else if (mine.isSuccess || votes) {
      const desired = pending.current.get(voter.id + ":" + target.key)
      void saveVote(target, !(desired ?? committedLike(target.key)))
    }
  }

  async function signInForLike() {
    if (!prompt) return
    try {
      sessionStorage.setItem(PENDING_LIKE, JSON.stringify({ ...prompt, expires: Date.now() + 15 * 60_000 }))
    } catch {
      toast("Allow session storage to return to this track after signing in.")
      return
    }
    await signIn()
  }

  // Email sign-in happens in this page, so the like is kept here and asked
  // about again once the person has signed in.
  function signInWithEmailForLike() {
    if (!prompt) return
    setResumed(prompt)
    setPrompt(null)
    setPanel(null)
    setJoinOpen(true)
  }

  return {
    current: current.data && votes && live ? { ...current.data, count: votes.votes[currentKey]?.people.length ?? 0, recent: votes.votes[currentKey]?.recent ?? 0 } : current.data, mine, voter: !!voter, votePending: vote.isPending,
    toggle, isLiked, countFor, canVote: !voter || mine.isSuccess || !!votes, confirmation, clearConfirmation, saveVote,
    prompt: panel === "like-sign-in" ? prompt : null, signingIn, signInForLike, signInWithEmailForLike,
    closePrompt: () => { clearConfirmation(); setPrompt(null); setPanel(fromLibrary ? "library" : null) },
  }
}

export type OfficeLikesModel = ReturnType<typeof useOfficeLikes>
