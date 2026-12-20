/** Developer tools: open a Track Record story for a preset or custom range of office days. */
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { dayOf } from "./copy"
import { RecordStory, type RecordRange } from "./RecordStory"

/** An office day key moved by whole days. */
function addDays(day: string, days: number) {
  const [y, m, d] = day.split("-").map(Number)
  return new Date(Date.UTC(y, m - 1, d + days, 12)).toISOString().slice(0, 10)
}

/** Preset ranges, counted in office days from today. */
export function presets(today: string): [string, RecordRange][] {
  const [y, m] = today.split("-").map(Number)
  const weekday = (new Date(`${today}T12:00:00Z`).getUTCDay() + 6) % 7
  const monthStart = `${today.slice(0, 7)}-01`
  const lastMonthEnd = addDays(monthStart, -1)
  return [
    ["Today", { from: today, to: today }],
    ["Yesterday", { from: addDays(today, -1), to: addDays(today, -1) }],
    ["This week", { from: addDays(today, -weekday), to: today }],
    ["This month", { from: monthStart, to: today }],
    ["Last month", { from: `${lastMonthEnd.slice(0, 7)}-01`, to: lastMonthEnd }],
    ["This year", { from: `${y}-01-01`, to: today }],
  ].filter(([, range]) => m > 0 && range) as [string, RecordRange][]
}

export function RecordLauncher() {
  const [today] = useState(() => dayOf(Date.now() / 1000))
  const [range, setRange] = useState<RecordRange | null>(null)
  const [from, setFrom] = useState(addDays(today, -6))
  const [to, setTo] = useState(today)
  const invalid = !from || !to || from > to

  const open = (event: FormEvent) => {
    event.preventDefault()
    if (!invalid) setRange({ from, to })
  }

  return (
    <section aria-labelledby="record-heading" className="grid gap-3">
      <h2 id="record-heading" className="font-heading text-xl">Track Record</h2>
      <div className="flex flex-wrap gap-2">
        {presets(today).map(([label, preset]) => (
          <Button key={label} variant="glass" size="sm" onClick={() => setRange(preset)}>{label}</Button>
        ))}
      </div>
      <form onSubmit={open} className="flex flex-wrap items-end gap-2">
        <label className="grid gap-1 text-xs text-muted-foreground">
          From
          <Input type="date" value={from} max={to || today} onChange={(event) => setFrom(event.target.value)} className="h-9 w-40" required />
        </label>
        <label className="grid gap-1 text-xs text-muted-foreground">
          To
          <Input type="date" value={to} min={from} max={today} onChange={(event) => setTo(event.target.value)} className="h-9 w-40" required />
        </label>
        <Button type="submit" size="sm" className="h-9" disabled={invalid}>Open story</Button>
      </form>
      <RecordStory range={range} onClose={() => setRange(null)} />
    </section>
  )
}
