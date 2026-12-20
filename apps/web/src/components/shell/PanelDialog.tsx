/**
 * A full-screen panel with no card: its content sits straight on a strong
 * blur of the player (the vibe picker's backdrop). The header stays put and
 * only the body scrolls, with its scrollbar space kept, so switching views
 * inside never shifts the layout.
 *
 * "column" centres a readable column (settings, profile, prompts); "fill"
 * hands the whole area below the header to the panel (the library).
 */
import { Dialog as DialogPrimitive } from "@base-ui/react/dialog"
import { XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import type { ReactNode } from "react"
import { Dialog, DialogPortal } from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"

interface PanelDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: ReactNode
  children: ReactNode
  returnFocus?: () => HTMLElement | null
  /** Where focus goes on open; the dialog itself by default. */
  initialFocus?: DialogPrimitive.Popup.Props["initialFocus"]
  /** Controls beside the title (a search field). */
  actions?: ReactNode
  layout?: "column" | "fill"
  /** Off while a prompt (join, recording consent) sits on top and needs the keyboard. */
  modal?: boolean
}

export const panelBackdrop =
  "fixed inset-0 z-50 bg-black/30 backdrop-blur-[28px] backdrop-saturate-150 transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none"

export function PanelDialog({ open, onOpenChange, title, children, returnFocus, initialFocus, actions, layout = "column", modal = true }: PanelDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} modal={modal}>
      <DialogPortal>
        <DialogPrimitive.Backdrop className={panelBackdrop} />
        <DialogPrimitive.Popup finalFocus={returnFocus} initialFocus={initialFocus}
          className="fixed inset-0 z-50 flex flex-col text-foreground outline-none transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none">
          <header className={cn("flex w-full shrink-0 items-center gap-3", layout === "fill" && "mx-auto max-w-[84rem]", "px-5 pt-[max(1.25rem,env(safe-area-inset-top))] pb-3 sm:gap-4 sm:px-10")}>
            <DialogPrimitive.Title className="shrink-0 font-heading text-2xl leading-tight font-normal">{title}</DialogPrimitive.Title>
            <div className="flex min-w-0 flex-1 items-center justify-end gap-3">{actions}</div>
            <DialogPrimitive.Close render={<Button variant="glass" size="icon-lg" className="shrink-0" />}>
              <XIcon aria-hidden="true" />
              <span className="sr-only">Close</span>
            </DialogPrimitive.Close>
          </header>
          {layout === "fill" ? <div className="flex min-h-0 flex-1">{children}</div> : (
            <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain [scrollbar-gutter:stable]">
              <div className={cn("mx-auto grid w-full max-w-3xl gap-7 px-5 pt-4 pb-[max(4rem,env(safe-area-inset-bottom))] sm:px-10")}>{children}</div>
            </div>
          )}
        </DialogPrimitive.Popup>
      </DialogPortal>
    </Dialog>
  )
}
