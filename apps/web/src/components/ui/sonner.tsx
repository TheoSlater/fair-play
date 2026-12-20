import type { CSSVars } from "@/lib/css-vars"
import { Toaster as Sonner, type ToasterProps } from "sonner"
import { CheckCircleIcon, InfoIcon, WarningIcon, XCircleIcon, SpinnerIcon } from "@phosphor-icons/react"

const toasterStyle: CSSVars = {
  "--normal-bg": "color-mix(in oklch, var(--popover) 62%, transparent)",
  // Rich colours, translucent so the toast's blur shows through.
  "--success-bg": "oklch(0.42 0.09 155 / 0.55)", "--success-border": "oklch(0.72 0.14 155 / 0.35)", "--success-text": "oklch(0.92 0.08 155)",
  "--info-bg": "oklch(0.42 0.08 245 / 0.55)", "--info-border": "oklch(0.72 0.12 245 / 0.35)", "--info-text": "oklch(0.92 0.06 245)",
  "--warning-bg": "oklch(0.45 0.09 75 / 0.55)", "--warning-border": "oklch(0.8 0.13 80 / 0.35)", "--warning-text": "oklch(0.94 0.08 85)",
  "--error-bg": "oklch(0.4 0.12 25 / 0.55)", "--error-border": "oklch(0.7 0.17 25 / 0.35)", "--error-text": "oklch(0.92 0.07 25)",
  "--normal-text": "var(--popover-foreground)",
  "--normal-border": "var(--border)",
  "--border-radius": "var(--radius)",
}

const Toaster = ({ ...props }: ToasterProps) => {
  return (
    <Sonner
      // Fair Play is always the dark room; colours come from the artwork-driven tokens below.
      theme="dark"
      className="toaster group"
      richColors
      icons={{
        success: (
          <CheckCircleIcon className="size-4" />
        ),
        info: (
          <InfoIcon className="size-4" />
        ),
        warning: (
          <WarningIcon className="size-4" />
        ),
        error: (
          <XCircleIcon className="size-4" />
        ),
        loading: (
          <SpinnerIcon className="size-4 animate-spin" />
        ),
      }}
      style={toasterStyle}
      toastOptions={{
        classNames: {
          toast: "cn-toast backdrop-blur-[28px] backdrop-saturate-150",
        },
      }}
      {...props}
    />
  )
}

export { Toaster }
