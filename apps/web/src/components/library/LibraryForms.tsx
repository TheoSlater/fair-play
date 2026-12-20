/** Importing a link into the library, and starting a Fair Play playlist. */
import { useState } from "react"
import { toast } from "sonner"
import { GenreInput } from "@/components/library/GenreInput"
import type { LibraryView } from "@/components/library/LibraryPanel"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect } from "@/components/ui/native-select"
import { Spinner } from "@/components/ui/spinner"
import { useLibraryActions } from "@/hooks/use-library"

export function ImportForm({ onDone, onTracks }: { onDone: (view: LibraryView) => void; onTracks: () => void }) {
  const actions = useLibraryActions()
  const [url, setUrl] = useState("")
  const [mode, setMode] = useState<"synced" | "managed">("synced")
  const [genres, setGenres] = useState<string[]>([])
  return (
    <form className="grid gap-4" onSubmit={(event) => {
      event.preventDefault()
      void actions.importTo({ url: url.trim(), mode, genres }).then((result) => {
        if (!result) return
        if ("tracks" in result) {
          toast("Added to the library.")
          onTracks()
        } else {
          if (result.existing) toast("Already in the library.")
          onDone({ name: "collection", id: result.collection })
        }
      })
    }}>
      <h3 className="font-heading text-2xl leading-tight">Import</h3>
      <label className="grid gap-1.5">
        <span className="text-sm text-muted-foreground">Link</span>
        <Input type="url" required value={url} autoFocus placeholder="Playlist, album or track link" onChange={(event) => setUrl(event.target.value)} />
      </label>
      <label className="grid justify-items-start gap-1.5">
        <span className="text-sm text-muted-foreground">Playlists</span>
        <NativeSelect value={mode} onChange={(event) => setMode(event.target.value === "managed" ? "managed" : "synced")}>
          <option value="synced">Keep in sync</option>
          <option value="managed">Fair Play copy</option>
        </NativeSelect>
      </label>
      <GenreInput label="Genres" showLabel value={genres} onChange={setGenres} />
      <Button type="submit" className="justify-self-start" disabled={!url.trim() || actions.importing}>
        {actions.importing && <Spinner />}Import
      </Button>
    </form>
  )
}

export function NewPlaylistForm({ onDone }: { onDone: (id: string) => void }) {
  const actions = useLibraryActions()
  const [title, setTitle] = useState("")
  const [genres, setGenres] = useState<string[]>([])
  return (
    <form className="grid gap-4" onSubmit={(event) => {
      event.preventDefault()
      void actions.create({ title: title.trim(), genres }).then((id) => { if (id) onDone(id) })
    }}>
      <h3 className="font-heading text-2xl leading-tight">New playlist</h3>
      <label className="grid gap-1.5">
        <span className="text-sm text-muted-foreground">Name</span>
        <Input required maxLength={120} value={title} autoFocus onChange={(event) => setTitle(event.target.value)} />
      </label>
      <GenreInput label="Genres" showLabel value={genres} onChange={setGenres} />
      <Button type="submit" className="justify-self-start" disabled={!title.trim() || actions.pending}>Create</Button>
    </form>
  )
}
