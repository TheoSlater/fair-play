import "@testing-library/jest-dom/vitest"
import { cleanup } from "@testing-library/react"
import { afterEach } from "vitest"

afterEach(() => cleanup())

// jsdom has no pointer capture; Sonner's swipe handling asks for it on press.
if (!Element.prototype.setPointerCapture) Element.prototype.setPointerCapture = () => {}

// jsdom has no canvas; drawings (the empty queue's dot matrix) just skip.
HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext
