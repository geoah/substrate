import { ExternalLink } from "@/components/external-link"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  catalogText,
  checkoutDetails,
  githubCloneUrl,
} from "@/lib/sandbox-catalog"

const quiet = "text-[13px] text-muted-foreground"

/** The repository of an environment or a repository record, with the branch
 * and folder that agents start from. */
export function RepositorySummary({ row }: { row: SubstrateRecord }) {
  const url = githubCloneUrl(catalogText(row, "repository"))
  if (!url)
    return (
      <p className={quiet}>
        {row.properties.environmentProvider
          ? "No repository"
          : "Checkout managed by the worker"}
      </p>
    )
  return (
    <>
      <ExternalLink
        href={url.replace(/\.git$/, "")}
        className="text-[13px] font-medium text-primary-text hover:underline"
      >
        {url}
      </ExternalLink>
      <p className={quiet}>
        {checkoutDetails(row)}
        {row.properties.githubAccount ? ", GitHub linked" : ""}
      </p>
    </>
  )
}
