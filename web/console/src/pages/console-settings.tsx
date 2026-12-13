/** Settings (`/settings`): how the console looks (saved on the repository's
 * console preference record, so every browser signed in looks the same),
 * what every agent may spend in a day, the owner's own contact, the account
 * and the proof of its name, where you are signed in,
 * the apps you approved, the way to the AI assistants page, a download of
 * everything, and for developers the system kinds, the raw tokens and what
 * this server says about itself. */

import { useState } from "react"
import { useMutation, useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { DownloadIcon } from "lucide-react"

import { InternalKindsSwitch } from "@/components/nav/internal-kinds-switch"
import { DocPage } from "@/components/identity/page-layout"
import { PageHeader } from "@/components/identity/page-header"
import { SectionHead } from "@/components/identity/section-head"
import {
  SettingRow,
  SettingsSection,
  WidthPicker,
} from "@/components/settings-page/setting-row"
import { SettingsSubNav } from "@/components/settings-page/settings-nav"
import { OwnerContactRow } from "@/components/settings-page/owner-contact-row"
import { SpendCapRow } from "@/components/settings-page/spend-cap-row"
import { VerifyDomainRow } from "@/components/settings-page/verify-domain-row"
import { Button, buttonVariants } from "@/components/ui/button"
import { Segmented } from "@/components/ui/segmented"
import { Spinner } from "@/components/ui/spinner"
import {
  Table,
  TableBody,
  TableCell,
  TableFrame,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { toast } from "@/components/ui/toast"
import {
  useConsolePreferences,
  useDensity,
  useLayoutWidths,
} from "@/hooks/use-console-preferences"
import { tokensQueryOptions } from "@/lib/api/auth"
import { downloadExport } from "@/lib/api/export"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { CORE_AUTHORITY, olderServerMessage } from "@/lib/api/http"
import { assistantAddress, isAssistantToken } from "@/lib/assistants"
import { isMachineryKind } from "@/lib/core-kinds"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { type ThemePreference } from "@/lib/console-preferences"
import { changeServer, checkForUpdates, nativeShell } from "@/lib/shell"
import {
  AccountRows,
  DeleteRepositoryRow,
  SignOutEverywhereRow,
} from "@/pages/account"
import { ApiTokens, AppTokenRows, SignedInRows } from "@/pages/tokens"
import { ExternalLink } from "@/components/external-link"

const RECORD_WIDTHS = [
  { value: "narrow", label: "Narrow", fill: "40%" },
  { value: "wide", label: "Wide", fill: "65%" },
  { value: "full", label: "Full", fill: "100%" },
] as const

const TABLE_WIDTHS = [
  { value: "wide", label: "Wide", fill: "75%" },
  { value: "full", label: "Full", fill: "100%" },
] as const

const DENSITIES = [
  { value: "comfortable", label: "Comfortable" },
  { value: "compact", label: "Compact" },
] as const

const THEMES = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
] as const

function LayoutRows() {
  const { preferences, busy, set } = useConsolePreferences()
  const widths = useLayoutWidths()
  const [density, setDensity] = useDensity()
  return (
    <>
      <SettingRow
        title="Record pages"
        description="How wide a record, a tool or a provider page is. Pages start at the left edge."
        control={
          <WidthPicker
            label="Record page width"
            value={widths.recordWidth}
            options={RECORD_WIDTHS}
            onChange={widths.setRecordWidth}
            disabled={busy}
          />
        }
      />
      <SettingRow
        title="Tables"
        description="Full width uses the whole window; wide keeps long lines readable on big screens."
        control={
          <WidthPicker
            label="Table width"
            value={widths.tableWidth}
            options={TABLE_WIDTHS}
            onChange={widths.setTableWidth}
            disabled={busy}
          />
        }
      />
      <SettingRow
        title="Table rows"
        description="How tall each row is in a collection’s table and in All data."
        control={
          <Segmented
            label="Table row height"
            value={density}
            options={DENSITIES}
            onChange={setDensity}
            disabled={busy}
          />
        }
      />
      <SettingRow
        title="Appearance"
        control={
          <Segmented
            label="Appearance"
            value={preferences.theme}
            options={THEMES}
            onChange={(theme: ThemePreference) => set("theme", theme)}
            disabled={busy}
          />
        }
      />
    </>
  )
}

/** The way to the AI assistants page, saying how many are connected and,
 * in three lines, how one connects: the page has each client's commands. */
export function AssistantsRow() {
  const tokens = useQuery(tokensQueryOptions)
  const connected = (tokens.data ?? []).filter(isAssistantToken).length
  return (
    <SettingRow
      title="Claude Code, Codex, Cursor and others"
      description={
        connected === 0
          ? "Let an AI assistant work with your data."
          : `${connected} connected. Open the page to see them or revoke one.`
      }
      control={
        <Button
          variant="outline"
          size="sm"
          nativeButton={false}
          render={<Link to="/settings/assistants" />}
        >
          Open
        </Button>
      }
    >
      <ol
        aria-label="How to connect an assistant"
        className="flex list-decimal flex-col gap-1 pl-5 text-[13px] text-muted-foreground"
      >
        <li>
          Give your assistant this address:{" "}
          <code className="font-mono text-[12px] [overflow-wrap:anywhere] text-foreground">
            {assistantAddress()}
          </code>
        </li>
        <li>When your browser opens this console, approve it.</li>
        <li>
          Open shows the exact steps for Claude Code, Codex, Claude and Cursor.
        </li>
      </ol>
    </SettingRow>
  )
}

function DownloadRow() {
  const download = useMutation({
    mutationFn: downloadExport,
    onSuccess: (name) =>
      toast.add({ type: "success", title: `Downloading ${name}.` }),
    onError: (error) =>
      toast.add({
        type: "error",
        title: "The download didn’t start",
        description:
          olderServerMessage(error, "make this download") ?? error.message,
      }),
  })
  return (
    <SettingRow
      title="Download everything"
      description="One file with all your data and its history, as of now."
      control={
        <Button
          variant="outline"
          size="sm"
          disabled={download.isPending}
          onClick={() => download.mutate()}
        >
          {download.isPending ? <Spinner /> : <DownloadIcon />}
          Download
        </Button>
      }
    />
  )
}

/** What this server says about itself in its discovery file: its version,
 * where its API is, and the features it lists. A feature is a group of
 * routes; its three facts sit under their own column headers, and the notice
 * column is drawn only where a feature carries one. A server older than the
 * revision count sends none, which reads as a dash and never as a number. */
export function ServerRows() {
  const server = useQuery(discoveryQueryOptions)
  const doc = server.data
  const features = doc?.features ?? []
  const notices = features.some((f) => f.notice)
  const summary = server.isError
    ? `It didn’t answer: ${server.error.message}`
    : doc
      ? `Version ${doc.server?.version ?? "unknown"} · API at ${doc.surfaces?.rest?.endpoint ?? "/api/v1"}`
      : "Asking…"
  return (
    <section aria-label="This server" className="mt-8 first:mt-6">
      <SectionHead title="This server" className="mt-0" />
      <p className="mb-3 max-w-[58ch] text-[13px] text-pretty text-muted-foreground">
        {summary}
      </p>
      {features.length > 0 ? (
        <div className="flex flex-col gap-2">
          <p className="max-w-[58ch] text-[12.5px] text-pretty text-faint">
            Each feature is a group of routes. Its stability says how far its
            shape is promised, and its revision goes up when it gains something.
          </p>
          <TableFrame>
            <Table aria-label="Features">
              <TableHeader>
                <TableRow>
                  <TableHead>Feature</TableHead>
                  <TableHead>Stability</TableHead>
                  <TableHead className="text-right">Revision</TableHead>
                  {notices && <TableHead>Notice</TableHead>}
                </TableRow>
              </TableHeader>
              <TableBody>
                {features.map((f) => (
                  <TableRow key={f.name}>
                    <TableCell className="font-mono text-xs">
                      {f.name}
                    </TableCell>
                    <TableCell className="text-muted-foreground">
                      {f.stability}
                    </TableCell>
                    <TableCell className="text-right text-muted-foreground tabular-nums">
                      {typeof f.revision === "number" ? f.revision : "—"}
                    </TableCell>
                    {notices && (
                      <TableCell className="min-w-[16rem] whitespace-normal text-muted-foreground">
                        {f.notice}
                      </TableCell>
                    )}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableFrame>
        </div>
      ) : null}
    </section>
  )
}

/** In a native app the substrate is the one the app was pointed at, and this
 * is the way to point it elsewhere; a browser's address bar already is. */
function ShellServerRow() {
  const shell = nativeShell()
  if (!shell) return null
  return (
    <SettingRow
      title="Server"
      description={
        <span className="font-mono [overflow-wrap:anywhere]">
          {shell.server}
        </span>
      }
      control={
        <Button variant="outline" size="sm" onClick={() => changeServer()}>
          Change server
        </Button>
      }
    />
  )
}

/** The native app's own version, and the check for a newer one: the app
 * checks by itself at launch, and this is the way to ask now. */
function ShellAppRow() {
  const shell = nativeShell()
  if (!shell?.version) return null
  return (
    <SettingRow
      title="App version"
      description={
        <span className="font-mono [overflow-wrap:anywhere]">
          {shell.version}
        </span>
      }
      control={
        shell.updates ? (
          <Button variant="outline" size="sm" onClick={() => checkForUpdates()}>
            Check for updates
          </Button>
        ) : undefined
      }
    />
  )
}

/** The app's privacy policy, as its release names it: in the browser. */
function ShellPrivacyRow() {
  const shell = nativeShell()
  if (!shell?.privacyPolicy) return null
  return (
    <SettingRow
      title="Privacy policy"
      description="What the app does with your data."
      control={
        <ExternalLink
          href={shell.privacyPolicy}
          className={buttonVariants({ variant: "outline", size: "sm" })}
        >
          Open
        </ExternalLink>
      }
    />
  )
}

function DeveloperSections() {
  const kinds = useQuery(kindsQueryOptions)
  const system = (kinds.data ?? []).filter((k) =>
    isMachineryKind(k.identity)
  ).length
  const [tokens, setTokens] = useState(false)
  return (
    <>
      <SettingsSection title="Registry">
        <SettingRow
          title="Show internal kinds"
          description="List models, LLM providers, agents, functions and other internal kinds in All data, the sidebar and quick search."
          control={<InternalKindsSwitch labeled={false} />}
        />
        <SettingRow
          title="System kinds"
          description={`The ${system || "built-in"} kinds of ${CORE_AUTHORITY}’s core, llm and console packages: the substrate’s own machinery.`}
          control={
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={
                <Link
                  to="/data/$authority"
                  params={{ authority: CORE_AUTHORITY }}
                />
              }
            >
              Browse
            </Button>
          }
        />
      </SettingsSection>
      <section aria-label="API tokens" className="mt-8 first:mt-6">
        <SectionHead
          title="API tokens"
          className="mt-0"
          actions={
            <Button
              variant="outline"
              size="sm"
              aria-expanded={tokens}
              onClick={() => setTokens((v) => !v)}
            >
              {tokens ? "Hide" : "Manage"}
            </Button>
          }
        />
        <p className="max-w-[58ch] text-[13px] text-pretty text-muted-foreground">
          Every signed-in browser and script is a token record with full access
          to your repository. Mint one for a script or a device; apps you
          approved hold narrower tokens under Apps.
        </p>
        {tokens && (
          <div className="mt-4">
            <ApiTokens />
          </div>
        )}
      </section>
      <ServerRows />
    </>
  )
}

export function ConsoleSettingsPage() {
  return (
    <DocPage className="pb-20">
      <PageHeader title="Settings" />
      <SettingsSubNav active="/settings" />
      <SettingsSection
        title="Layout"
        hint="saved in your substrate, so every browser you sign in from looks the same"
      >
        <LayoutRows />
      </SettingsSection>
      <SettingsSection title="Agents" id="agents">
        <SpendCapRow />
      </SettingsSection>
      <SettingsSection title="Account">
        <OwnerContactRow />
        <AccountRows afterName={<VerifyDomainRow />} />
      </SettingsSection>
      <SettingsSection title="Your data">
        <DownloadRow />
      </SettingsSection>
      <SettingsSection
        title="Danger zone"
        hint="nothing here can be undone"
        id="danger"
        danger
      >
        <DeleteRepositoryRow />
      </SettingsSection>
    </DocPage>
  )
}

export function SettingsSessionsPage() {
  const shell = nativeShell()
  return (
    <DocPage className="pb-20">
      <PageHeader
        title="Sessions"
        description="Browsers, devices, and command-line sign-ins with access to your repository."
      />
      <SettingsSubNav active="/settings/sessions" />
      {shell && (
        <SettingsSection title="This app">
          <ShellServerRow />
          <ShellAppRow />
          <ShellPrivacyRow />
        </SettingsSection>
      )}
      <SignedInRows />
      <SettingsSection title="End sessions">
        <SignOutEverywhereRow />
      </SettingsSection>
    </DocPage>
  )
}

export function SettingsAppsPage() {
  return (
    <DocPage className="pb-20">
      <PageHeader
        title="Apps"
        description="Apps you approved; each reaches only the records you let it."
      />
      <SettingsSubNav active="/settings/apps" />
      <AppTokenRows />
    </DocPage>
  )
}

export function SettingsDeveloperPage() {
  return (
    <DocPage className="pb-20">
      <PageHeader
        title="Developer"
        description="System kinds, API tokens, and server capabilities."
      />
      <SettingsSubNav active="/settings/developer" />
      <DeveloperSections />
    </DocPage>
  )
}
