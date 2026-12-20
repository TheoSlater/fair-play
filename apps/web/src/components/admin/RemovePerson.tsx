/** Removing someone: they become "Former member". Their current name confirms it. */
import { useState, type FormEvent } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { usePeopleActions } from "@/hooks/use-auth"
import type { ManagedPerson } from "@/lib/api/auth"

export function RemovePerson({ person, onClose }: { person: ManagedPerson; onClose: () => void }) {
  const { remove } = usePeopleActions()
  const [typed, setTyped] = useState("")
  const matches = typed.trim() === person.name
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!matches) return
    remove.mutate({ id: person.id, confirm: typed.trim() }, {
      onSuccess: () => { toast(`${person.name} removed`); onClose() },
      onError: (error) => { toast(error.message) },
    })
  }
  return (
    <Dialog open onOpenChange={(open) => { if (!open && !remove.isPending) onClose() }}>
      <DialogContent showCloseButton={false} className="bg-popover/95 backdrop-blur-xl">
        <form onSubmit={submit} className="grid gap-4">
          <DialogHeader>
            <DialogTitle className="font-heading text-2xl font-normal">Remove {person.name}?</DialogTitle>
            <DialogDescription>Their name, email and sign-ins are deleted. Their requests and likes stay as Former member.</DialogDescription>
          </DialogHeader>
          <label className="grid gap-2">
            <span className="text-sm">Type <span className="font-medium">{person.name}</span> to confirm</span>
            <Input value={typed} onChange={(event) => setTyped(event.target.value)} autoComplete="off" spellCheck={false} autoFocus />
          </label>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={remove.isPending}>Cancel</Button>
            <Button type="submit" variant="destructive" disabled={!matches || remove.isPending}>{remove.isPending ? "Removing…" : "Remove"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
