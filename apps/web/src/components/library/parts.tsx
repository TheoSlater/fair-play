/**
 * The library's building blocks: covers that fill their square, LED genre
 * crates, section heads, and the round "more" button that opens a menu.
 */
import { DotsThreeIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { AnimatePresence, m, useReducedMotion } from "motion/react"
import { useRef, useState, type ReactNode } from "react"
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { LedMatrix } from "@/components/vibes/LedMatrix"
import type { Look } from "@/components/vibes/led"

/** Artwork that always covers its box, with the title's initial behind it. */
export function Art({ src, title, className }: { src?: string; title: string; className?: string }) {
  const [failed, setFailed] = useState<string | null>(null)
  const show = !!src && failed !== src
  return (
    <span aria-hidden="true" className={cn("relative grid shrink-0 place-items-center overflow-hidden bg-foreground/8 font-heading text-muted-foreground", className)}>
      <span>{(title || "?").trim().charAt(0).toUpperCase()}</span>
      {show && <img src={src} alt="" loading="lazy" decoding="async" className="absolute inset-0 size-full object-cover" onError={() => setFailed(src ?? null)} />}
    </span>
  )
}

/** Exit for items leaving a list or grid: a short fade and settle. */
export const leaving = { opacity: 0, scale: 0.96, transition: { duration: 0.25, ease: [0.2, 0.8, 0.2, 1] as const } }

export function Section({ title, count, action, children, className }: { title: ReactNode; count?: number; action?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cn("min-w-0", className)}>
      <div className="mb-3.5 flex items-baseline justify-between gap-3">
        <h3 className="flex items-baseline gap-2 font-heading text-[1.375rem] leading-tight">
          {title}
          {count !== undefined && <span className="font-sans text-sm text-muted-foreground tabular-nums">{count}</span>}
        </h3>
        {action}
      </div>
      {children}
    </section>
  )
}

export function TextLink({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" onClick={onClick}
      className="rounded-full text-sm text-muted-foreground outline-none transition-colors duration-150 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50">
      {children}
    </button>
  )
}

/** A "…" menu; `floating` sits on artwork and shows on hover. */
export function MoreMenu({ label, children, floating, className }: { label: string; children: ReactNode; floating?: boolean; className?: string }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger aria-label={label}
        className={cn(
          "grid size-8 shrink-0 place-items-center rounded-full outline-none transition-[opacity,background-color,color] duration-150 focus-visible:opacity-100 focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-expanded:opacity-100",
          floating
            ? "bg-black/55 text-white backdrop-blur-md hover:bg-black/75 [@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover/item:opacity-100"
            : "text-muted-foreground hover:bg-foreground/10 hover:text-foreground [@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover/item:opacity-100",
          className,
        )}>
        <DotsThreeIcon weight="bold" className="size-5" aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-56">{children}</DropdownMenuContent>
    </DropdownMenu>
  )
}

export interface CoverItem { id: string; title: string; subtitle?: ReactNode; art?: string; onOpen: () => void; menu?: ReactNode; badge?: ReactNode
  /** Called when someone points at or focuses it, to start loading what it opens. */
  prefetch?: () => void
  /** Round artwork, for artists. */
  round?: boolean }

/** A square cover with its title underneath; the whole tile opens it. */
export function CoverTile({ item }: { item: CoverItem }) {
  return (
    <div className="group/item relative min-w-0">
      <button type="button" onClick={item.onOpen} onPointerEnter={item.prefetch} onFocus={item.prefetch} className="block w-full min-w-0 rounded-xl text-left outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
        <Art src={item.art} title={item.title}
          className={cn("aspect-square w-full text-4xl", item.round ? "rounded-full" : "rounded-xl", "shadow-[0_10px_30px_-12px_rgb(0_0_0/0.6)] transition-transform duration-300 ease-[cubic-bezier(0.2,0.8,0.2,1)] group-hover/item:scale-[1.03] motion-reduce:transition-none")} />
        <span className="mt-2.5 block truncate font-medium">{item.title}</span>
        {item.subtitle && <span className="flex min-w-0 items-center gap-1.5 truncate text-sm text-muted-foreground">{item.subtitle}</span>}
      </button>
      {item.badge && <span className="pointer-events-none absolute top-2 left-2">{item.badge}</span>}
      {item.menu && <MoreMenu floating label={`More for ${item.title}`} className="absolute top-2 right-2">{item.menu}</MoreMenu>}
    </div>
  )
}

/** Covers in a wrapping grid, or a single scrolling shelf. */
export function Covers({ items, shelf, label }: { items: CoverItem[]; shelf?: boolean; label: string }) {
  const still = useReducedMotion()
  return (
    <ul aria-label={label} className={shelf
      ? "-mx-1 -mt-1 grid auto-cols-[9rem] grid-flow-col gap-5 overflow-x-auto px-1 pt-1 pb-1.5 [scrollbar-width:none] sm:auto-cols-[10rem]"
      : "grid grid-cols-[repeat(auto-fill,minmax(9rem,1fr))] gap-x-5 gap-y-7 sm:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))]"}>
      <AnimatePresence initial={false}>
        {items.map((item) => (
          <m.li key={item.id} className="min-w-0" exit={still ? { opacity: 0 } : leaving}>
            <CoverTile item={item} />
          </m.li>
        ))}
      </AnimatePresence>
    </ul>
  )
}

/** A genre as a lit LED panel, waking under the pointer. */
export function Crate({ name, count, look, onOpen }: { name: string; count: number; look: Look; onOpen: () => void }) {
  const still = !!useReducedMotion()
  const [hot, setHot] = useState(false)
  const pointer = useRef<{ x: number; y: number } | null>(null)
  return (
    <button type="button" onClick={onOpen}
      onPointerEnter={() => setHot(true)}
      onPointerLeave={() => { setHot(false); pointer.current = null }}
      onPointerMove={(event) => {
        const box = event.currentTarget.getBoundingClientRect()
        pointer.current = { x: (event.clientX - box.left) / box.width, y: (event.clientY - box.top) / box.height }
      }}
      className="relative isolate h-33 w-full overflow-hidden rounded-[1.125rem] text-left text-white outline-none transition-transform duration-300 ease-[cubic-bezier(0.2,0.8,0.2,1)] will-change-transform hover:scale-[1.03] focus-visible:ring-[3px] focus-visible:ring-ring/50 motion-reduce:transition-none">
      <LedMatrix look={look} energy={hot ? 1 : 0.35} pointer={pointer} still={still} className="absolute inset-0 -z-2 size-full" />
      {/* The vibe cards' scrim, so the name reads over any pattern. */}
      <span className="absolute inset-x-0 bottom-0 -z-1 h-3/4 bg-linear-to-t from-black/75 via-black/40 to-transparent" />
      <span className="absolute bottom-3.5 left-4 grid gap-0.5">
        <span className="font-heading text-[1.375rem] leading-[1.05]">{name}</span>
        <span className="text-[0.8125rem] text-white/65 tabular-nums">{count} {count === 1 ? "track" : "tracks"}</span>
      </span>
    </button>
  )
}

/** A wide LED banner heading a genre page. */
export function Banner({ look, title, meta, actions }: { look: Look; title: string; meta: ReactNode; actions?: ReactNode }) {
  const still = !!useReducedMotion()
  const [hot, setHot] = useState(false)
  const pointer = useRef<{ x: number; y: number } | null>(null)
  return (
    <div onPointerEnter={() => setHot(true)}
      onPointerLeave={() => { setHot(false); pointer.current = null }}
      onPointerMove={(event) => {
        const box = event.currentTarget.getBoundingClientRect()
        pointer.current = { x: (event.clientX - box.left) / box.width, y: (event.clientY - box.top) / box.height }
      }}
      className="relative isolate flex min-h-50 flex-wrap items-end gap-4 overflow-hidden rounded-[1.375rem] p-6 text-white">
      <LedMatrix look={look} cols={64} energy={hot ? 0.9 : 0.5} pointer={pointer} still={still} className="absolute inset-0 -z-2 size-full" />
      <span className="absolute inset-0 -z-1 bg-linear-to-t from-black/60 to-transparent to-70%" />
      <div className="grid min-w-0 gap-1">
        <h3 className="font-heading text-4xl leading-none break-words sm:text-[2.75rem]">{title}</h3>
        <p className="text-sm opacity-80">{meta}</p>
      </div>
      {actions && <div className="ml-auto flex items-center gap-2">{actions}</div>}
    </div>
  )
}

/** Header for a collection, album or catalogue folder. */
export function DetailHead({ art, title, meta, children }: { art?: string; title: ReactNode; meta: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-5 sm:flex-row sm:items-end">
      <Art src={art} title={typeof title === "string" ? title : ""} className="size-36 rounded-2xl text-5xl shadow-[0_18px_40px_-16px_rgb(0_0_0/0.7)] sm:size-44" />
      <div className="grid min-w-0 flex-1 gap-3">
        <div className="grid min-w-0 gap-1">
          {typeof title === "string" ? <h3 className="font-heading text-3xl leading-tight break-words sm:text-4xl">{title}</h3> : title}
          <p className="flex flex-wrap gap-x-3 text-sm text-muted-foreground">{meta}</p>
        </div>
        {children && <div className="flex flex-wrap items-center gap-2">{children}</div>}
      </div>
    </div>
  )
}

export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-4 py-2">
      <p role="status" className="text-muted-foreground">{children}</p>
      {action}
    </div>
  )
}
