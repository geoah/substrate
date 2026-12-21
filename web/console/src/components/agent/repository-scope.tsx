import { useState } from "react"

import { Input } from "@/components/ui/input"

export function RepositoryScope({
  directory,
  allowUnset = false,
}: {
  directory: string
  allowUnset?: boolean
}) {
  const folder = directory === "." ? "" : directory
  const [scope, setScope] = useState(
    folder ? "folder" : allowUnset && !directory ? "unset" : "all"
  )
  return (
    <fieldset className="min-w-0 space-y-2 text-sm">
      <legend className="font-medium">Files the agent can change</legend>
      <div className="flex flex-wrap gap-x-5 gap-y-2">
        {[
          ["all", "Whole repository"],
          ["folder", "One folder"],
          ...(allowUnset ? [["unset", "Not specified"]] : []),
        ].map(([id, text]) => (
          <label className="flex items-center gap-2" key={id}>
            <input
              type="radio"
              name="scope"
              value={id}
              checked={scope === id}
              onChange={() => setScope(id)}
            />
            {text}
          </label>
        ))}
      </div>
      <label hidden={scope !== "folder"} className="block space-y-1">
        <span className="font-medium">Folder path</span>
        <Input
          name="directory"
          defaultValue={folder}
          required
          disabled={scope !== "folder"}
          placeholder="services/api"
          spellCheck={false}
          autoCapitalize="none"
        />
      </label>
      <p className="text-[13px] text-muted-foreground">
        {scope === "folder" &&
          "Enter a path from the repository root. Edits include its subfolders. "}
        The agent can read the whole checkout. The top-level{" "}
        <code>.github</code> folder is always protected.
      </p>
    </fieldset>
  )
}
