import { useAuthMethods } from "@/hooks/use-auth"
import { useTerms } from "@/hooks/use-instance"
import { AnimatePresence, LayoutGroup, m, useIsPresent, useReducedMotion } from "motion/react"
import { useId, useState } from "react"
import { LikeBurst } from "@/components/motion/like-burst"
import { useLatched } from "@/hooks/use-latched"
import { HeartIcon } from "@phosphor-icons/react"
import { PanelDialog } from "@/components/shell/PanelDialog"
import { Button } from "@/components/ui/button"
import type { OfficeLikesModel } from "@/hooks/use-office-likes"
import type { OfficeLike } from "@/lib/api/types"

/**
 * The heart: just the icon and the office count, no surface. Pressed fills it
 * in the room's accent; the fill pops in with a short spring (none under
 * reduced motion). With `burst`, a like you just made also sets off a
 * dot-matrix flourish around the heart.
 */
export function LikeButton({ item, liked, busy, onClick, burst = false }: {
  item: Pick<OfficeLike, "count"> & { track: Pick<OfficeLike["track"], "title"> }
  liked: boolean
  busy: boolean
  onClick: () => void
  burst?: boolean
}) {
  const { room } = useTerms()
  const countId = useId()
  const still = useReducedMotion()
  // Only a like this button asked for plays the burst, not likes loading in.
  const [armed, setArmed] = useState(false)
  const [bursts, setBursts] = useState(0)
  const [wasLiked, setWasLiked] = useState(liked)
  if (liked !== wasLiked) {
    setWasLiked(liked)
    if (liked && armed) setBursts((n) => n + 1)
    if (armed) setArmed(false)
  }
  return (
    <button type="button" aria-describedby={countId} aria-label={`${liked ? "Unlike" : "Like"} ${item.track.title}`}
      aria-pressed={liked} disabled={busy} onClick={() => { if (burst && !liked) setArmed(true); onClick() }}
      className="group/like -m-2 inline-flex items-center gap-1.5 rounded-full p-2 text-muted-foreground tabular-nums outline-none transition-colors duration-150 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50 aria-pressed:text-primary"
    >
      <LayoutGroup>
      {/* The heart glides aside as the count appears or goes, rather than jumping. */}
      <m.span layout={still ? false : "position"} transition={{ type: "spring", bounce: 0, duration: 0.35 }} className="relative grid">
      {bursts > 0 && <LikeBurst key={bursts} />}
      <m.span key={liked ? "on" : "off"} className="grid"
        initial={still || !liked ? false : { scale: 0.6 }} animate={{ scale: 1 }}
        transition={{ type: "spring", bounce: 0, duration: 0.35 }}>
        <HeartIcon weight={liked ? "fill" : "regular"} className="size-5 transition-transform duration-150 group-active/like:scale-90" aria-hidden="true" />
      </m.span>
      </m.span>
      {/* The count rolls to its new value rather than snapping. */}
      <span className="relative grid" aria-hidden="true">
        <AnimatePresence initial={false}>
          {item.count > 0 && <Count key={item.count} value={item.count} up={liked} still={!!still} />}
        </AnimatePresence>
      </span>
      </LayoutGroup>
      <span id={countId} className="sr-only" aria-live="polite">{item.count} {room} {item.count === 1 ? "like" : "likes"}</span>
    </button>
  )
}

export function LikeSignInPanel({ likes, googleEnabled: queueGoogle }: { likes: OfficeLikesModel; googleEnabled: boolean }) {
  // The instance's sign-in methods; until they load, the queue's Google flag stands in.
  const methods = useAuthMethods().data
  const googleEnabled = methods?.google ?? queueGoogle
  const passwordEnabled = methods?.password ?? false
  const live = likes.confirmation ? { ...likes.confirmation, confirming: true } : likes.prompt ? { ...likes.prompt, confirming: false } : null
  // The prompt clears as the dialog closes; keep its content through the fade.
  const target = useLatched(live, (a, b) => a.key === b.key && a.title === b.title && a.confirming === b.confirming)
  const close = likes.confirmation ? likes.clearConfirmation : likes.closePrompt
  const alreadyLiked = !!target?.confirming && likes.mine.data?.includes(target.key)
  return (
    <PanelDialog open={!!live} title={target?.confirming ? "Confirm like" : "Sign in to like tracks"}
      onOpenChange={(open) => { if (!open) close() }}>
      {target && (
        <div className="grid justify-items-start gap-4">
          <p>
            {target.confirming
              ? alreadyLiked ? `You already like “${target.title}”.` : `Like “${target.title}”?`
              : "Sign in to count one like per person."}
          </p>
          {target.confirming ? (
            alreadyLiked ? <Button onClick={close}>Done</Button> :
              <Button disabled={likes.votePending} onClick={() => void likes.saveVote(target, true)}>Like this track</Button>
          ) : googleEnabled || passwordEnabled ? (
            <div className="flex flex-wrap gap-2">
              {googleEnabled && <Button disabled={likes.signingIn} onClick={() => void likes.signInForLike()}>Sign in with Google</Button>}
              {passwordEnabled && <Button variant={googleEnabled ? "outline" : "default"} onClick={likes.signInWithEmailForLike}>Sign in with email</Button>}
            </div>
          ) : (
            <p className="text-muted-foreground">Sign-in is unavailable right now.</p>
          )}
        </div>
      )}
    </PanelDialog>
  )
}

/**
 * One value of the count. A leaving value steps out of the flow as soon as it
 * starts to fade, so the heart glides to its new place at once, in step.
 */
function Count({ value, up, still }: { value: number; up: boolean; still: boolean }) {
  const present = useIsPresent()
  const shift = still ? 0 : 8
  return (
    <m.span layout="position" className={present ? "text-sm" : "absolute top-0 left-0 text-sm"}
      initial={{ opacity: 0, y: up ? shift : -shift, filter: still ? "blur(0px)" : "blur(2px)" }}
      animate={{ opacity: 1, y: 0, filter: "blur(0px)" }}
      exit={{ opacity: 0, y: up ? -shift : shift, filter: still ? "blur(0px)" : "blur(2px)" }}
      transition={{ type: "spring", duration: 0.35, bounce: 0 }}>
      {value}
    </m.span>
  )
}
