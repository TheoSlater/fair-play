import * as React from "react"
import { CaretDownIcon } from "@phosphor-icons/react"
import { cn } from "cn"

/** A native <select> dressed like Input: same surface, border, radius and focus ring. */
function NativeSelect({ className, children, ...props }: React.ComponentProps<"select">) {
  return (
    <span data-slot="native-select" className={cn("relative inline-flex", className)}>
      <select
        className="h-9 w-full min-w-0 cursor-pointer appearance-none rounded-4xl border border-input bg-input/30 py-1 pr-8 pl-3 text-base text-foreground transition-colors outline-none hover:bg-input/50 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 md:text-sm [&>option]:bg-popover [&>option]:text-popover-foreground"
        {...props}
      >
        {children}
      </select>
      <CaretDownIcon aria-hidden="true" className="pointer-events-none absolute top-1/2 right-3 size-3.5 -translate-y-1/2 text-muted-foreground" />
    </span>
  )
}

export { NativeSelect }
