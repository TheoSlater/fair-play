/**
 * The configured catalogue for code outside React (names, icons and the
 * long-recording gate). useServicesSync keeps it in step; nothing here
 * knows any particular catalogue.
 */
import type { CatalogueIcon, PublicService } from "@/lib/api/providers"

let catalogue: PublicService | undefined

export function setCurrentCatalogue(service: PublicService | undefined) {
  catalogue = service
}

export const currentCatalogue = (): PublicService | undefined => catalogue

/** The catalogue's name for its service id, if it is the catalogue. */
export const catalogueName = (service: string): string | undefined => (catalogue && service === catalogue.id ? catalogue.name : undefined)

/** The catalogue's icon for its service id, if it is the catalogue. */
export const catalogueIcon = (service: string): CatalogueIcon | undefined => (catalogue && service === catalogue.id ? catalogue.icon : undefined)
