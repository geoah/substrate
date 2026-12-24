/** The three lists behind Sandboxes on a server that keeps machines. */

import { useQuery } from "@tanstack/react-query"
import { FolderGit2Icon, LaptopMinimalIcon, ServerIcon } from "lucide-react"

import { CatalogRows, EmptyCatalog } from "@/components/machines/catalog-list"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import {
  isMachine,
  machineHardware,
  otherVersion,
  preparationReport,
} from "@/lib/machines"
import {
  catalogLabel,
  catalogText,
  checkoutDetails,
  environmentsOn,
  machineOf,
  providerStanding,
  runtimeName,
  standingOf,
  type Catalog,
} from "@/lib/sandbox-catalog"
import { refId } from "@/lib/tools"

function count(n: number): string {
  return n === 1 ? "1 environment" : `${n} environments`
}

export function MachineList({ catalog }: { catalog: Catalog }) {
  const server = useQuery(discoveryQueryOptions).data?.server?.version
  if (!catalog.providers.length)
    return (
      <EmptyCatalog
        icon={<ServerIcon />}
        title="No machines yet"
        to="/sandboxes/machines/new"
        action="Add machine"
      >
        Add a computer of yours, such as a home server. Agents can then work on
        your code there.
      </EmptyCatalog>
    )
  return (
    <CatalogRows
      className="mt-6"
      to="/sandboxes/machines/$id"
      rows={catalog.providers.map((machine) => {
        const standing = providerStanding(machine, catalog.workers)
        const used = environmentsOn(machine, catalog.environments).length
        return {
          id: machine.id,
          label: catalogLabel(machine),
          standing,
          lines: [
            isMachine(machine)
              ? machineHardware(machine)
              : "A worker set up by hand",
            used > 0 && count(used),
            // The server brings its program over SSH by itself.
            machine.properties.connect === "agent" &&
              otherVersion(machine, server) &&
              "Its program has another version than this server",
          ],
        }
      })}
    />
  )
}

export function RepositoryList({ catalog }: { catalog: Catalog }) {
  if (!catalog.repositories.length)
    return (
      <EmptyCatalog
        icon={<FolderGit2Icon />}
        title="No repositories yet"
        to="/sandboxes/repositories/new"
        action="Add repository"
      >
        Add the GitHub repository that agents should work on.
      </EmptyCatalog>
    )
  return (
    <CatalogRows
      className="mt-6"
      to="/sandboxes/repositories/$id/edit"
      rows={catalog.repositories.map((row) => {
        const slug = catalogText(row, "repository")
        return {
          id: row.id,
          label: catalogLabel(row),
          lines: [
            [slug !== catalogLabel(row) && slug, checkoutDetails(row)]
              .filter(Boolean)
              .join(", "),
          ],
        }
      })}
    />
  )
}

export function EnvironmentList({ catalog }: { catalog: Catalog }) {
  const { environments, providers, repositories } = catalog
  if (!environments.length) {
    if (!providers.length)
      return (
        <EmptyCatalog
          icon={<ServerIcon />}
          title="First, a machine"
          to="/sandboxes/machines/new"
          action="Add machine"
        >
          An environment runs on a computer of yours. Add one, then choose the
          repository to work on.
        </EmptyCatalog>
      )
    return (
      <EmptyCatalog
        icon={<LaptopMinimalIcon />}
        title="No environments yet"
        to="/sandboxes/environments/new"
        action="Add environment"
      >
        {repositories.length
          ? "Choose a repository and a machine. Substrate gets it ready for agents."
          : "Name a GitHub repository and choose a machine. Substrate gets it ready for agents."}
      </EmptyCatalog>
    )
  }
  return (
    <CatalogRows
      className="mt-6"
      to="/sandboxes/environments/$id"
      rows={environments.map((env) => {
        const provider = providers.find(
          (p) => p.id === refId(env.properties.environmentProvider)
        )
        const machine = machineOf(env, catalog)
        const slug = catalogText(env, "repository")
        const failed =
          machine?.properties.enabled === true &&
          env.properties.status === "failed"
        return {
          id: env.id,
          label: catalogLabel(env),
          standing: standingOf(env, catalog),
          lines: [
            slug !== catalogLabel(env) && slug,
            [
              provider ? catalogLabel(provider) : "A worker of its own",
              env.properties.runtime && runtimeName(env),
            ]
              .filter(Boolean)
              .join(", "),
            failed ? preparationReport(env).reason : undefined,
          ],
        }
      })}
    />
  )
}
