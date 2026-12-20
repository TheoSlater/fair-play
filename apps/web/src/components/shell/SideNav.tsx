/**
 * The full-screen panels' frame (library, profile): one scroller across the
 * whole width, a sidebar held in place on wide screens and a row of pills on
 * narrow ones, with the content centred beside it.
 */
import type { ReactNode, Ref } from "react"

export function SideLayout({ ref, nav, children }: { ref?: Ref<HTMLDivElement>; nav: ReactNode; children: ReactNode }) {
  return (
    // The scrollbar stays at the edge; the sidebar and content are centred inside.
    <div ref={ref} className="min-h-0 flex-1 overflow-y-auto overscroll-contain [container-type:size] [scrollbar-gutter:stable]">
      <div className="mx-auto flex w-full max-w-[84rem]">
        {nav}
        <div className="min-w-0 flex-1 px-5 pt-1 pb-[max(5rem,env(safe-area-inset-bottom))] sm:px-10 lg:pr-8 lg:pl-3">
          <div className="grid grid-cols-[minmax(0,1fr)] gap-9">{children}</div>
        </div>
      </div>
    </div>
  )
}

export function SideNav({ label, children }: { label: string; children: ReactNode }) {
  return (
    <nav aria-label={label} className="sticky top-0 hidden max-h-[100cqh] w-60 shrink-0 self-start content-start gap-6 overflow-y-auto overscroll-contain pt-2 pr-4 pb-6 pl-7 [scrollbar-width:none] lg:grid">
      {children}
    </nav>
  )
}

export function SideGroup({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <div className="grid gap-0">
      {title && <p className="px-3 pb-1.5 text-[0.8125rem] text-muted-foreground">{title}</p>}
      {children}
    </div>
  )
}

export function SideItem({ children, current, count, onClick }: { children: ReactNode; current?: boolean; count?: number; onClick: () => void }) {
  return (
    <div className="group/side-item py-px">
      <button type="button" aria-current={current || undefined} onClick={onClick}
        className="flex h-9 w-full min-w-0 items-center justify-between gap-3 rounded-[0.625rem] px-3 text-left text-muted-foreground outline-none group-hover/side-item:bg-foreground/6 group-hover/side-item:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current]:bg-foreground/10 aria-[current]:text-foreground">
        {children}
        {count !== undefined && <small className="text-xs tabular-nums opacity-70">{count}</small>}
      </button>
    </div>
  )
}

/** The sidebar's top level as pills, for screens too narrow for it. */
export function PillNav({ label, children }: { label: string; children: ReactNode }) {
  return (
    <nav aria-label={label} className="-mx-1 flex gap-1.5 overflow-x-auto px-1 py-1 [scrollbar-width:none] lg:hidden">
      {children}
    </nav>
  )
}

export function Pill({ children, current, onClick }: { children: ReactNode; current?: boolean; onClick: () => void }) {
  return (
    <button type="button" aria-current={current || undefined} onClick={onClick}
      className="h-9 shrink-0 rounded-full px-4 text-sm text-muted-foreground outline-none transition-colors duration-150 hover:bg-foreground/8 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current]:bg-foreground/12 aria-[current]:text-foreground">
      {children}
    </button>
  )
}
