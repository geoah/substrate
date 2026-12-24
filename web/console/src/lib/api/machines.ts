/** The machines that environments run on. How each stands is in its
 * `llm/environmentprovider` and `llm/environment` record; these are the
 * three things a person asks for now. */

import { request, rootPath } from "./http"

/** The server's feature that keeps connections to machines. */
export const MACHINES_FEATURE = "machines"

/** Its revision that reads a repository with an SSH key too. */
export const REPOSITORY_KEYS_REVISION = 2

/** The one answer that holds the token of a machine's agent. */
export interface MachineToken {
  provider: string
  token: string
  /** Installs the agent on the machine and connects it. */
  command: string
}

export interface MachineStatus {
  provider: string
  status: string
  statusDetail?: string
  offeredHostKey?: string
  lastSeen?: string
}

export interface EnvironmentStatus {
  environment: string
  status: string
  statusDetail?: string
  statusAt?: string
}

/** Makes the token that a machine's agent connects with, and ends the one
 * before it. */
export function newMachineToken(id: string): Promise<MachineToken> {
  return request<MachineToken>("POST", rootPath("machines", id, "token"))
}

/** Tries a machine now. */
export function connectMachine(id: string): Promise<MachineStatus> {
  return request<MachineStatus>("POST", rootPath("machines", id, "connect"))
}

/** Prepares an environment on a machine anew. */
export function prepareEnvironment(id: string): Promise<EnvironmentStatus> {
  return request<EnvironmentStatus>(
    "POST",
    rootPath("environments", id, "prepare")
  )
}
