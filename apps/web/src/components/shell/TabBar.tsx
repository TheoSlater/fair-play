import { ListIcon, MagnifyingGlassIcon, PlayIcon } from "@phosphor-icons/react"
import { cn } from "cn"

export type Tab = "player" | "queue" | "search"

const TABS: { id: Tab; label: string; icon: typeof PlayIcon }[] = [
  { id: "player", label: "Player", icon: PlayIcon },
  { id: "queue", label: "Up next", icon: ListIcon },
  { id: "search", label: "Search", icon: MagnifyingGlassIcon },
]

/** Phones only: the three places, as a bottom bar. */
export function TabBar({ current, queueCount, onSelect }: { current: Tab; queueCount: number; onSelect: (tab: Tab) => void }) {
  return (
    <nav aria-label="Sections" className="fixed inset-x-4 bottom-[max(0.75rem,env(safe-area-inset-bottom))] z-40 mx-auto grid h-[var(--tabbar-height)] max-w-sm grid-cols-3 gap-1 rounded-full border border-foreground/10 bg-popover/85 p-1.5 shadow-[0_8px_32px_oklch(0_0_0/0.25)] backdrop-blur-xl sm:hidden">
      {TABS.map(({ id, label, icon: Icon }) => (
        <button
          key={id}
          type="button"
          aria-current={current === id ? "page" : undefined}
          onClick={() => onSelect(id)}
          className={cn("relative flex rounded-full transition-colors duration-150 aria-[current=page]:bg-foreground/10 flex-col items-center justify-center gap-0.5 text-xs text-muted-foreground outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:ring-inset active:bg-accent/50 aria-[current=page]:text-foreground")}
        >
          <Icon className="size-6" weight={current === id ? "fill" : "regular"} aria-hidden="true" />
          {label}
          {id === "queue" && <span className="absolute top-1 left-[calc(50%+12px)] text-xs tabular-nums">{queueCount}</span>}
        </button>
      ))}
    </nav>
  )
}
