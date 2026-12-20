import * as React from "react"
import { Drawer } from "vaul"
import { XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { Button } from "@/components/ui/button"
import { pushPortalLayer } from "@/components/ui/portal-layer"

/**
 * Whether the open sheet is modal. Vaul's Drawer.Overlay returns early, before
 * one of its hooks, when `modal` is false, so switching `modal` on an open sheet
 * (as discovery does while the name or recording dialog is up) would change its
 * hook count and crash. SheetContent keys the overlay on this value instead, so
 * a switch remounts it.
 */
const SheetModal = React.createContext(true)

/** Shared Vaul surface. Only the handle drags the sheet, leaving lists and inputs alone. */
function Sheet(props: React.ComponentProps<typeof Drawer.Root>) {
  return (
    <SheetModal.Provider value={props.modal ?? true}>
      <Drawer.Root shouldScaleBackground={false} handleOnly autoFocus noBodyStyles repositionInputs={false} {...props} />
    </SheetModal.Provider>
  )
}

const SheetTrigger = Drawer.Trigger
const SheetClose = Drawer.Close

function SheetContent({
  className, children, side = "bottom", showCloseButton = true, onOpenAutoFocus, onCloseAutoFocus, onEscapeKeyDown, ref, ...props
}: React.ComponentProps<typeof Drawer.Content> & {
  side?: "top" | "right" | "bottom" | "left"
  showCloseButton?: boolean
}) {
  const previousFocus = React.useRef<HTMLElement | null>(null)
  const modal = React.useContext(SheetModal)
  const [element, setElement] = React.useState<HTMLDivElement | null>(null)
  // While open, dialogs portal into this sheet so they sit inside its focus trap.
  React.useEffect(() => (element ? pushPortalLayer(element) : undefined), [element])
  const setRefs = React.useCallback((node: HTMLDivElement | null) => {
    setElement(node)
    if (typeof ref === "function") ref(node)
    else if (ref) ref.current = node
  }, [ref])
  return (
    <Drawer.Portal>
      <Drawer.Overlay key={modal ? "modal" : "inline"} data-slot="sheet-overlay" className="sheet-overlay fixed inset-0 z-50 bg-black/60 backdrop-blur-xs" />
      <Drawer.Content
        ref={setRefs}
        data-slot="sheet-content"
        onEscapeKeyDown={(event) => {
          // Escape in a dialog opened over this sheet closes that dialog only.
          if (event.target instanceof Element && event.target.closest('[data-slot="dialog-content"]')) event.preventDefault()
          onEscapeKeyDown?.(event)
        }}
        data-side={side}
        aria-describedby={undefined}
        onOpenAutoFocus={(event) => {
          previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
          onOpenAutoFocus?.(event)
        }}
        onCloseAutoFocus={(event) => {
          onCloseAutoFocus?.(event)
          if (!event.defaultPrevented) {
            event.preventDefault()
            if (previousFocus.current?.isConnected) previousFocus.current.focus({ preventScroll: true })
          }
        }}
        className={cn("sheet-content fixed z-50 flex flex-col bg-popover text-sm text-popover-foreground shadow-lg outline-none", className)}
        {...props}
      >
        <Drawer.Handle aria-label="Drag to close" className="sheet-handle mx-auto mt-3 mb-1 shrink-0 bg-foreground/25" />
        {children}
        {showCloseButton && (
          <Drawer.Close asChild>
            <Button variant="ghost" className="absolute top-4 right-4" size="icon-lg" aria-label="Close">
              <XIcon />
            </Button>
          </Drawer.Close>
        )}
      </Drawer.Content>
    </Drawer.Portal>
  )
}

function SheetHeader({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="sheet-header" className={cn("flex flex-col gap-1.5 p-6", className)} {...props} />
}
function SheetFooter({ className, ...props }: React.ComponentProps<"div">) {
  return <div data-slot="sheet-footer" className={cn("mt-auto flex flex-col gap-2 p-6", className)} {...props} />
}
function SheetTitle({ className, ...props }: React.ComponentProps<typeof Drawer.Title>) {
  return <Drawer.Title data-slot="sheet-title" className={cn("font-heading text-base font-medium text-foreground", className)} {...props} />
}
function SheetDescription({ className, ...props }: React.ComponentProps<typeof Drawer.Description>) {
  return <Drawer.Description data-slot="sheet-description" className={cn("text-sm text-muted-foreground", className)} {...props} />
}
export { Sheet, SheetTrigger, SheetClose, SheetContent, SheetHeader, SheetFooter, SheetTitle, SheetDescription }
