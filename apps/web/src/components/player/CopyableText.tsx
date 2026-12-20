/** Now-playing text that copies itself when clicked. */
import { cn } from "cn"
import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react"
import { toast } from "sonner"

/**
 * Copy text. Uses the Clipboard API where the page may (a secure page with clipboard
 * permission), otherwise the legacy copy command: the Pi's plain-HTTP address, or a
 * browser that denies clipboard-write.
 */
export async function copyText(text: string): Promise<void> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // Permission denied: still within the click's activation, so the copy command can run.
    }
  }
  legacyCopy(text)
}

function legacyCopy(text: string): void {
  const field = document.createElement("textarea")
  field.value = text
  field.setAttribute("readonly", "")
  field.style.position = "fixed"
  field.style.opacity = "0"
  document.body.append(field)
  field.select()
  const copied = document.execCommand("copy")
  field.remove()
  if (!copied) throw new Error("Copy unavailable")
}

interface CopyableTextProps {
  text: string
  /** What is copied, for the accessible name and toast: "title", "artist", "album". */
  label: string
  className?: string
}

/**
 * An inline span, so it sits inside the heading or paragraph without breaking its
 * line clamp or ellipsis. Hover shows a faint dotted underline and the copy cursor;
 * a click (or Enter/Space when focused) copies and briefly tints the text.
 */
export function CopyableText({ text, label, className }: CopyableTextProps) {
  const [copied, setCopied] = useState(false)
  const hintId = useId()
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])

  const copy = async () => {
    try {
      await copyText(text)
      toast(`${label.charAt(0).toUpperCase()}${label.slice(1)} copied`)
      setCopied(true)
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => setCopied(false), 1200)
    } catch {
      toast(`Couldn’t copy the ${label}`)
    }
  }

  const onKeyDown = (event: KeyboardEvent<HTMLSpanElement>) => {
    if (event.key !== "Enter" && event.key !== " ") return
    event.preventDefault()
    void copy()
  }

  // The text stays the accessible name (so the heading still reads as the title); "Copy title" is its description.
  return (
    <span
      role="button"
      tabIndex={0}
      aria-describedby={hintId}
      data-copied={copied || undefined}
      onClick={() => void copy()}
      onKeyDown={onKeyDown}
      className={cn(
        "cursor-copy rounded-sm decoration-current/0 decoration-dotted decoration-1 underline-offset-[0.2em] transition-[color,text-decoration-color] duration-200 ease-out outline-none",
        "underline hover:decoration-current/40 focus-visible:decoration-current/40 focus-visible:ring-[3px] focus-visible:ring-ring/50",
        "data-copied:text-primary",
        className,
      )}
    >
      {text}
      <span id={hintId} hidden>{`Copy ${label}`}</span>
    </span>
  )
}

/**
 * The same text as a link to it in the person's music app, in a new tab (the
 * service's page hands over to its app where one is installed).
 */
export function OpenableText({ text, label, href, app }: { text: string; label: string; href: string; app: string }) {
  const hintId = useId()
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      aria-describedby={hintId}
      className={cn(
        "rounded-sm decoration-current/0 decoration-dotted decoration-1 underline-offset-[0.2em] transition-[color,text-decoration-color] duration-200 ease-out outline-none",
        "underline hover:decoration-current/40 focus-visible:decoration-current/40 focus-visible:ring-[3px] focus-visible:ring-ring/50",
      )}
    >
      {text}
      <span id={hintId} hidden>{`Open ${label} in ${app}`}</span>
    </a>
  )
}
