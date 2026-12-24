import { useMutation, useQueryClient } from "@tanstack/react-query"

import { connectMachine } from "@/lib/api/machines"

/** Tries a machine now and reads again how it stands. */
export function useTryMachine(id: string) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => connectMachine(id),
    onSettled: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
}
