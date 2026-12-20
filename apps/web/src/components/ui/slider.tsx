import { Slider as SliderPrimitive } from "@base-ui/react/slider"
import { cn } from "cn"
import { useState } from "react"

import type { CSSVars } from "@/lib/css-vars"

type SliderValue = number | readonly number[]

const firstOf = (value: SliderValue | undefined): number | undefined =>
  value === undefined ? undefined : typeof value === "number" ? value : value[0]

/**
 * Fair Play: a single horizontal slider cuts the track away around its thumb,
 * so the thumb stands clear with the room showing through the gap. The cut is
 * a mask on the track centred where Base UI places the thumb (edge alignment:
 * the thumb's centre travels from half its width to the far end minus half).
 */
function cutoutStyle(ratio: number): CSSVars {
  const centre = `calc(var(--slider-thumb-w) / 2 + ${ratio.toFixed(4)} * (100% - var(--slider-thumb-w)))`
  const mask = `linear-gradient(to right, #000 calc(${centre} - var(--slider-cut)), transparent calc(${centre} - var(--slider-cut)), transparent calc(${centre} + var(--slider-cut)), #000 calc(${centre} + var(--slider-cut)))`
  return { maskImage: mask, WebkitMaskImage: mask }
}

function Slider({
  className,
  defaultValue,
  value,
  min = 0,
  max = 100,
  orientation = "horizontal",
  onValueChange,
  getAriaValueText,
  "aria-label": ariaLabel,
  ...props
}: SliderPrimitive.Root.Props & Pick<SliderPrimitive.Thumb.Props, "getAriaValueText" | "aria-label">) {
  const _values = Array.isArray(value)
    ? value
    : Array.isArray(defaultValue)
      ? defaultValue
      : [min, max]

  // The live value of a single-thumb slider, controlled or not, for the cut-out.
  const [uncontrolled, setUncontrolled] = useState(() => firstOf(defaultValue) ?? min)
  const single = _values.length === 1 && orientation === "horizontal"
  const current = firstOf(value) ?? uncontrolled
  const ratio = max > min ? Math.min(1, Math.max(0, (current - min) / (max - min))) : 0

  return (
    <SliderPrimitive.Root
      className={cn("[--slider-cut:calc(var(--slider-thumb-w)/2+4px)] [--slider-thumb-w:8px] data-horizontal:w-full data-vertical:h-full", className)}
      data-slot="slider"
      defaultValue={defaultValue}
      value={value}
      min={min}
      max={max}
      orientation={orientation}
      thumbAlignment="edge"
      onValueChange={(next, details) => {
        const head = firstOf(next)
        if (head !== undefined) setUncontrolled(head)
        onValueChange?.(next, details)
      }}
      {...props}
    >
      <SliderPrimitive.Control className="relative flex w-full touch-none items-center select-none data-disabled:opacity-50 data-horizontal:h-6 data-vertical:h-full data-vertical:min-h-40 data-vertical:w-auto data-vertical:flex-col">
        <SliderPrimitive.Track
          data-slot="slider-track"
          style={single ? cutoutStyle(ratio) : undefined}
          className="relative grow overflow-hidden rounded-4xl bg-foreground/18 select-none data-horizontal:h-2.5 data-horizontal:w-full data-vertical:h-full data-vertical:w-2.5"
        >
          <SliderPrimitive.Indicator
            data-slot="slider-range"
            className="bg-primary select-none data-horizontal:h-full data-vertical:w-full"
          />
        </SliderPrimitive.Track>
        {Array.from({ length: _values.length }, (_, index) => (
          <SliderPrimitive.Thumb
            data-slot="slider-thumb"
            key={index}
            aria-label={ariaLabel}
            getAriaValueText={getAriaValueText}
            className="block h-6 w-(--slider-thumb-w) shrink-0 rounded-full bg-primary ring-ring/50 transition-[box-shadow,transform] duration-150 ease-out select-none hover:ring-4 focus-visible:ring-4 focus-visible:outline-hidden active:scale-y-[0.92] disabled:pointer-events-none disabled:opacity-50"
          />
        ))}
      </SliderPrimitive.Control>
    </SliderPrimitive.Root>
  )
}

export { Slider }
