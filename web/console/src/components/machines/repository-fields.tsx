/** The fields of a code repository: where it is, and the commands that set
 * it up and test it. The form of an environment uses them too. */

import { FormField, MoreOptions, RowChoices } from "@/components/machines/parts"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import {
  commandProblem,
  type RepositoryFields,
  type RepositoryText,
} from "@/lib/repository-form"
import { cn } from "@/lib/utils"

const COMMANDS: readonly {
  name: RepositoryText
  label: string
  help: string
  example: string
}[] = [
  {
    name: "setupCommand",
    label: "Set up",
    help: "Installs what the code needs. It runs once, when an environment is made ready.",
    example: "mise install && npm ci",
  },
  {
    name: "checkCommand",
    label: "Check",
    help: "Tests a change. Agents run it before they show you their work.",
    example: "npm test",
  },
  {
    name: "startCommand",
    label: "Start (optional)",
    help: "Runs before every command, for example to start a database.",
    example: "service postgresql start",
  },
]

export function RepositoryForm({
  id,
  fields,
  onChange,
  autoFocus,
}: {
  /** Starts the ids of the fields. */
  id: string
  fields: RepositoryFields
  onChange: (part: Partial<RepositoryFields>) => void
  autoFocus?: boolean
}) {
  const area = (name: RepositoryText, mono: boolean, example?: string) => (
    <Textarea
      id={`${id}-${name}`}
      rows={1}
      maxLength={mono ? undefined : 2048}
      placeholder={example}
      autoCapitalize={mono ? "none" : undefined}
      autoCorrect={mono ? "off" : undefined}
      spellCheck={!mono}
      className={cn("max-h-72 min-h-9", mono && "font-mono")}
      value={fields[name]}
      onChange={(event) => onChange({ [name]: event.target.value })}
    />
  )
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap gap-4">
        <div className="min-w-0 flex-[2] basis-64">
          <FormField
            label="GitHub repository"
            htmlFor={`${id}-address`}
            help="Its owner/name, or a link to it."
          >
            <Input
              id={`${id}-address`}
              autoFocus={autoFocus}
              placeholder="example/shop"
              inputMode="url"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              value={fields.address}
              onChange={(event) => onChange({ address: event.target.value })}
            />
          </FormField>
        </div>
        <div className="min-w-0 flex-1 basis-36">
          <FormField label="Branch" htmlFor={`${id}-base`}>
            <Input
              id={`${id}-base`}
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              value={fields.base}
              onChange={(event) => onChange({ base: event.target.value })}
            />
          </FormField>
        </div>
      </div>
      {COMMANDS.map(({ name, label, help, example }) => {
        const problem = commandProblem(name, fields[name])
        return (
          <FormField
            key={name}
            label={label}
            help={
              problem ? (
                <span role="alert" className="text-destructive">
                  {problem}
                </span>
              ) : (
                help
              )
            }
            htmlFor={`${id}-${name}`}
          >
            {area(name, true, example)}
          </FormField>
        )
      })}
      <FormField
        label="Notes for agents (optional)"
        help="How you like things done here. Agents read this, so keep passwords out."
        htmlFor={`${id}-instructions`}
      >
        {area("instructions", false, "Write tests for every fix.")}
      </FormField>
      <MoreOptions>
        <FormField label="Name" htmlFor={`${id}-label`}>
          <Input
            id={`${id}-label`}
            maxLength={160}
            placeholder="The repository’s own"
            value={fields.label}
            onChange={(event) => onChange({ label: event.target.value })}
          />
        </FormField>
        <RowChoices
          legend="Files that agents can change"
          value={fields.scope}
          onChange={(scope) => onChange({ scope })}
          options={[
            {
              value: "all",
              label: "The whole repository",
              help: "The .github folder is always protected.",
            },
            {
              value: "folder",
              label: "One folder",
              help: "Agents still read everything.",
            },
          ]}
        />
        {fields.scope === "folder" && (
          <FormField label="Folder" htmlFor={`${id}-directory`}>
            <Input
              id={`${id}-directory`}
              placeholder="services/api"
              autoCapitalize="none"
              spellCheck={false}
              value={fields.directory}
              onChange={(event) => onChange({ directory: event.target.value })}
            />
          </FormField>
        )}
        <FormField
          label="Files that call for a new setup"
          help="One per line. When one changes on the branch, the environment is made ready anew."
          htmlFor={`${id}-inputs`}
        >
          <Textarea
            id={`${id}-inputs`}
            rows={2}
            className="font-mono"
            placeholder="package-lock.json"
            autoCapitalize="none"
            spellCheck={false}
            value={fields.setupInputs}
            onChange={(event) => onChange({ setupInputs: event.target.value })}
          />
        </FormField>
        <FormField
          label="Minutes that setting up may take"
          htmlFor={`${id}-minutes`}
        >
          <Input
            id={`${id}-minutes`}
            className="w-28"
            inputMode="numeric"
            placeholder="30"
            value={fields.setupMinutes}
            onChange={(event) => onChange({ setupMinutes: event.target.value })}
          />
        </FormField>
        {(fields.setup || fields.check) && (
          <>
            <FormField
              label="Older notes on setting up"
              htmlFor={`${id}-setup`}
            >
              {area("setup", false)}
            </FormField>
            <FormField label="Older notes on checking" htmlFor={`${id}-check`}>
              {area("check", false)}
            </FormField>
          </>
        )}
      </MoreOptions>
    </div>
  )
}
