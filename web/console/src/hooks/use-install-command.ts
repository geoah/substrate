import { useState } from "react"

import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { newMachineToken } from "@/lib/api/machines"

/** The command that puts Substrate's program on a machine, made for the page
 * that shows it. The server gives its token once and ends the machine's link
 * at once, so what holds this has to outlast the machine's state. */
export function useInstallCommand(machine: string, made?: string) {
  const [command, setCommand] = useState(made)
  const make = useSecretMutation({
    mutationKey: ["machine-token", machine],
    mutationFn: async () => (await newMachineToken(machine)).command,
    onSuccess: setCommand,
  })
  return { command, make }
}

export type InstallCommandState = ReturnType<typeof useInstallCommand>
