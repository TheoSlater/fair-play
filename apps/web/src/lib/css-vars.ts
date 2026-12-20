import type { CSSProperties } from "react"

/** Inline style that also sets CSS custom properties, typed without assertions. */
export type CSSVars = CSSProperties & { [name: `--${string}`]: string | number }
