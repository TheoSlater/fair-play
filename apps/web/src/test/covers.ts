/** Synthetic 40 x 40 RGBA covers for palette and theme tests. */
export type Rgb = [number, number, number]

export function cover(regions: { color: Rgb; share: number }[], alpha = 255): Uint8ClampedArray {
  const pixels = 40 * 40
  const data = new Uint8ClampedArray(pixels * 4)
  let index = 0
  regions.forEach(({ color, share }, r) => {
    const count = r === regions.length - 1 ? pixels - index : Math.round(pixels * share)
    for (let i = 0; i < count && index < pixels; i++, index++) {
      data.set([color[0], color[1], color[2], alpha], index * 4)
    }
  })
  return data
}

export const COVERS = {
  warmOrange: cover([{ color: [232, 118, 38], share: 0.55 }, { color: [120, 52, 22], share: 0.3 }, { color: [250, 210, 150], share: 0.15 }]),
  coolBlue: cover([{ color: [30, 70, 160], share: 0.6 }, { color: [12, 24, 60], share: 0.3 }, { color: [140, 190, 240], share: 0.1 }]),
  monochrome: cover([{ color: [30, 30, 30], share: 0.5 }, { color: [128, 128, 128], share: 0.3 }, { color: [235, 235, 235], share: 0.2 }]),
  nearWhite: cover([{ color: [250, 250, 246], share: 0.85 }, { color: [220, 40, 40], share: 0.15 }]),
  neon: cover([{ color: [0, 255, 70], share: 0.5 }, { color: [255, 0, 255], share: 0.5 }]),
  black: cover([{ color: [2, 2, 4], share: 1 }]),
  transparent: cover([{ color: [255, 0, 0], share: 1 }], 0),
} satisfies Record<string, Uint8ClampedArray>
