import {
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
} from "@/lib/core-kinds"

export const catalogSections = {
  environments: {
    to: "/sandboxes/environments",
    label: "Environments",
    create: "Add environment",
    edit: "Edit environment",
    one: "Environment",
    kind: ENVIRONMENT_KIND,
    description:
      "A repository on one of your machines, with its tools installed. Agents work on the code there.",
    empty: "Add an environment, then grant agents access to its tools.",
  },
  machines: {
    to: "/sandboxes/machines",
    label: "Machines",
    create: "Add machine",
    edit: "Edit machine",
    one: "Machine",
    kind: ENVIRONMENT_PROVIDER_KIND,
    description:
      "The computers that agents run commands on. Substrate never picks one of its own: agents work only on what you add here.",
    empty: "Add a connected worker to start offering environments.",
  },
  repositories: {
    to: "/sandboxes/repositories",
    label: "Repositories",
    create: "Add repository",
    edit: "Edit repository",
    one: "Repository",
    kind: CODE_REPOSITORY_KIND,
    description:
      "The GitHub repositories that agents work on, and the commands that set them up and test them.",
    empty: "Add a repository to give agents a starting point for code changes.",
  },
} as const

export const sandboxSections = Object.values(catalogSections)
