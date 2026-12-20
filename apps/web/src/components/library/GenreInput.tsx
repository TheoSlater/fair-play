/**
 * Genre tags with autocomplete over the office's whole vocabulary, custom
 * genres included. Enter adds the highlighted suggestion, a comma (typed or
 * pasted) adds what's typed; Backspace in an empty field removes the last tag.
 */
import { Combobox } from "@base-ui/react/combobox"
import { PlusIcon, XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { useId, useState } from "react"
import { suggestGenres, useGenres } from "@/hooks/use-library"

export const MAX_GENRES = 12

const tidy = (text: string) => text.trim().replace(/\s+/g, " ").slice(0, 40)
const same = (a: string, b: string) => a.toLocaleLowerCase() === b.toLocaleLowerCase()

interface GenreInputProps {
  value: string[]
  onChange: (genres: string[]) => void
  label: string
  /** Show the label to sighted users too (forms); otherwise it is for screen readers. */
  showLabel?: boolean
  disabled?: boolean
  autoFocus?: boolean
  className?: string
}

export function GenreInput({ value, onChange, label, showLabel, disabled, autoFocus, className }: GenreInputProps) {
  const id = useId()
  const [query, setQuery] = useState("")
  const genres = useGenres()
  const known = genres.data ?? []
  const typed = tidy(query)
  const suggestions = suggestGenres(known, typed, value)
  const isNew = !!typed && !known.some((genre) => same(genre.name, typed)) && !value.some((name) => same(name, typed))
  const items = isNew ? [...suggestions.filter((name) => !same(name, typed)), typed] : suggestions
  const full = value.length >= MAX_GENRES

  function add(names: string[], rest = "") {
    const next = [...value]
    for (const raw of names.map(tidy).filter(Boolean)) {
      const canonical = known.find((genre) => same(genre.name, raw))?.name ?? raw
      if (!next.some((existing) => same(existing, canonical)) && next.length < MAX_GENRES) next.push(canonical)
    }
    if (next.length !== value.length) onChange(next)
    setQuery(rest)
  }

  /** A comma, typed or pasted, ends a genre. */
  function type(text: string) {
    if (!text.includes(",")) return setQuery(text)
    const parts = text.split(",")
    add(parts.slice(0, -1), parts.at(-1)?.trimStart() ?? "")
  }

  return (
    <div className={cn("grid gap-1.5", className)}>
      <label htmlFor={id} className={showLabel ? "text-sm text-muted-foreground" : "sr-only"}>{label}</label>
      <Combobox.Root<string, true>
        multiple
        items={items}
        filter={null}
        autoHighlight
        value={value}
        onValueChange={(next, details) => {
          // Escape would clear every tag; it only closes the suggestions here.
          if (details.reason === "escape-key") return
          onChange(next.slice(0, MAX_GENRES))
          setQuery("")
        }}
        inputValue={query}
        onInputValueChange={type}
        disabled={disabled}
      >
        <Combobox.InputGroup className="flex min-h-9 w-full cursor-text flex-wrap items-center gap-1 rounded-3xl border border-input bg-input/30 px-1.5 py-1 transition-colors focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50 has-disabled:opacity-50">
          <Combobox.Chips className="contents">
            {value.map((name) => (
              <Combobox.Chip key={name} aria-label={name}
                className="flex h-6 items-center gap-0.5 rounded-full bg-foreground/8 pr-0.5 pl-2.5 text-xs outline-none data-highlighted:bg-foreground/16 focus-visible:ring-2 focus-visible:ring-ring/50">
                {name}
                <Combobox.ChipRemove aria-label={`Remove ${name}`}
                  className="grid size-5 place-items-center rounded-full text-muted-foreground transition-colors hover:bg-foreground/10 hover:text-foreground">
                  <XIcon className="size-3" aria-hidden="true" />
                </Combobox.ChipRemove>
              </Combobox.Chip>
            ))}
            <Combobox.Input id={id} autoFocus={autoFocus} disabled={disabled || full}
              placeholder={value.length ? "" : "Add genres"}
              onKeyDown={(event) => {
                if (event.key === "Enter" && !items.length && typed) {
                  event.preventDefault()
                  add([typed])
                }
              }}
              className="h-7 min-w-24 flex-1 bg-transparent px-1.5 text-base outline-none placeholder:text-muted-foreground md:text-sm" />
          </Combobox.Chips>
        </Combobox.InputGroup>
        <Combobox.Portal>
          <Combobox.Positioner className="isolate z-50 outline-none" sideOffset={6}>
            <Combobox.Popup className="relative max-h-[min(var(--available-height),18rem)] w-(--anchor-width) origin-(--transform-origin) overflow-y-auto overscroll-contain rounded-[1rem] bg-popover/80 p-1.5 text-sm text-popover-foreground shadow-2xl ring-1 ring-foreground/5 transition-[opacity,scale] duration-150 ease-out before:pointer-events-none before:absolute before:inset-0 before:-z-1 before:rounded-[inherit] before:backdrop-blur-2xl data-starting-style:scale-95 data-starting-style:opacity-0 data-ending-style:scale-95 data-ending-style:opacity-0 motion-reduce:transition-none data-empty:hidden">
              <Combobox.List>
                {(name: string) => (
                  <Combobox.Item key={name} value={name}
                    className="flex cursor-default items-center gap-2 rounded-[0.625rem] px-3 py-2 outline-none select-none data-highlighted:bg-foreground/10">
                    {isNew && name === typed
                      ? <><PlusIcon className="size-3.5 text-muted-foreground" aria-hidden="true" />Add “{name}”</>
                      : name}
                  </Combobox.Item>
                )}
              </Combobox.List>
            </Combobox.Popup>
          </Combobox.Positioner>
        </Combobox.Portal>
      </Combobox.Root>
    </div>
  )
}
