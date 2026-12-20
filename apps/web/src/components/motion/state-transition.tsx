/**
 * Swap one state for another with a soft scale + blur + fade (spring, no bounce).
 *
 * Adapted for Fair Play from a shared component: it renders with `m` (the app
 * runs Motion under <LazyMotion strict>), and it defaults to mode="sync" with
 * the states stacked in one grid cell instead of mode="popLayout". popLayout
 * injects a <style> element at runtime, which the server's CSP
 * (style-src 'self') blocks; stacking gives the same overlap without it.
 */
import { AnimatePresence, m, type AnimatePresenceProps, type HTMLMotionProps } from "motion/react"
import type { Key, ReactNode } from "react"
import { cn } from "cn"

const defaultInitial: HTMLMotionProps<"div">["initial"] = { opacity: 0, scale: 0.25, filter: "blur(4px)" }
const defaultAnimate: HTMLMotionProps<"div">["animate"] = { opacity: 1, scale: 1, filter: "blur(0px)" }
const defaultExit: HTMLMotionProps<"div">["exit"] = { opacity: 0, scale: 0.25, filter: "blur(4px)" }
const defaultTransition: HTMLMotionProps<"div">["transition"] = { type: "spring", duration: 0.3, bounce: 0 }

export type StateTransitionProps = Omit<HTMLMotionProps<"div">, "children" | "key"> & {
  /** Identifies the state being rendered. React's special `key` prop is not available inside a component. */
  stateKey: Key
  children: ReactNode
  mode?: AnimatePresenceProps["mode"]
  presenceInitial?: AnimatePresenceProps["initial"]
  /** Classes for the grid cell that stacks the outgoing and incoming states. */
  stackClassName?: string
}

export function StateTransition({
  stateKey,
  children,
  mode = "sync",
  presenceInitial = false,
  initial = defaultInitial,
  animate = defaultAnimate,
  exit = defaultExit,
  transition = defaultTransition,
  className,
  stackClassName,
  ...motionProps
}: StateTransitionProps) {
  return (
    <div className={cn("grid [grid-template-areas:'stack'] *:[grid-area:stack]", stackClassName)}>
      <AnimatePresence mode={mode} initial={presenceInitial}>
        <m.div {...motionProps} key={stateKey} className={className} initial={initial} animate={animate} exit={exit} transition={transition}>
          {children}
        </m.div>
      </AnimatePresence>
    </div>
  )
}
