export const catalogSections = {
  repositories: {
    to: "/sandboxes/repositories",
    label: "Code repositories",
    create: "Add repository",
    edit: "Edit repository",
    description:
      "Choose a GitHub.com repository, the branch to start from and which files the agent can change.",
    empty: "Add a repository to give agents a starting point for code changes.",
  },
  providers: {
    to: "/sandboxes/providers",
    label: "Environment providers",
    create: "Add provider",
    edit: "Edit provider",
    description:
      "Group workers that run Docker or Agent Substrate. Each worker serves one environment.",
    empty:
      "Group one or more connected workers to start offering environments.",
  },
  environments: {
    to: "/sandboxes/environments",
    label: "Environments",
    create: "Add environment",
    edit: "Edit environment",
    description:
      "Pair a provider with an optional repository. Each environment uses a dedicated worker and starts sandboxes on demand.",
    empty: "Add an environment, then grant agents access to its tools.",
  },
  credentials: {
    to: "/sandboxes/credentials",
    label: "Credentials",
    description:
      "Manage worker authentication, private checkouts and GitHub publishing separately. Keep tokens and passwords out of repository guidance.",
  },
} as const

export const sandboxSections = Object.values(catalogSections)
