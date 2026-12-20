/** Small artwork with the title's initial underneath; a failed image falls back to the initial quietly. */
import { cn } from "cn"
import { useState } from "react"

export function TrackThumb({ title, art, size = "md", className }: { title: string; art?: string; size?: "md" | "lg" | "xl"; className?: string }) {
  const [failed, setFailed] = useState<string | null>(null)
  const initial = (title || "?").trim().charAt(0).toUpperCase()
  const showImage = Boolean(art) && failed !== art
  return (
    <span
      aria-hidden="true"
      className={cn(
        "relative grid shrink-0 place-items-center overflow-hidden rounded-md bg-secondary font-heading text-muted-foreground",
        size === "md" && "size-12 text-lg",
        size === "lg" && "size-14 text-lg",
        size === "xl" && "size-20 text-2xl sm:size-28",
        className,
      )}
    >
      <span>{initial}</span>
      {showImage && (
        <img src={art} alt="" loading="lazy" decoding="async" className="absolute inset-0 size-full object-cover" onError={() => setFailed(art ?? null)} />
      )}
    </span>
  )
}
