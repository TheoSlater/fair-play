/** Adding a whole album or playlist into the library. Only shown to people signed in with Google. */
import { BooksIcon } from "@phosphor-icons/react"
import { useState } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { useLibraryActions, useLibraryEditor } from "@/hooks/use-library"
import type { LibraryImportBody } from "@/lib/api/endpoints"

export function ImportToLibrary({ body, variant = "glass" }: { body: LibraryImportBody; variant?: "glass" | "ghost" }) {
  const editor = useLibraryEditor()
  const actions = useLibraryActions()
  const [done, setDone] = useState(false)
  if (!editor) return null
  return (
    <Button variant={variant} size="sm" disabled={actions.importing || done} onClick={() => {
      void actions.importTo(body).then((result) => {
        if (!result) return
        setDone(true)
        toast("existing" in result && result.existing ? "Already in the library." : "Added to the library.")
      })
    }}>
      {actions.importing ? <Spinner /> : <BooksIcon aria-hidden="true" />}{done ? "In the library" : "Add to library"}
    </Button>
  )
}
