/**
 * How many columns an auto-fill grid currently lays out, read from its
 * computed template and kept current as it resizes. Lets a grid show whole
 * rows only, rather than leaving a ragged last row.
 */
import { useCallback, useEffect, useState } from "react"

export function useGridColumns(): [(node: HTMLElement | null) => void, number] {
  const [node, setNode] = useState<HTMLElement | null>(null)
  const [columns, setColumns] = useState(0)
  useEffect(() => {
    if (!node) return
    const read = () => setColumns(getComputedStyle(node).gridTemplateColumns.split(" ").filter(Boolean).length)
    read()
    if (typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(read)
    observer.observe(node)
    return () => observer.disconnect()
  }, [node])
  return [useCallback((next: HTMLElement | null) => setNode(next), []), columns]
}

/** The most items that fill whole rows: all of them when there's less than a row. */
export function wholeRows(count: number, columns: number): number {
  if (columns <= 1 || count <= columns) return count
  return count - (count % columns)
}
