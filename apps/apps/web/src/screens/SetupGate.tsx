import { SubstrateError } from "@substrate/client"
import {
  BarButton,
  LargeTitle,
  NavBar,
  ProblemBox,
  Section,
  Spinner,
  useSubstrate,
  VerbatimRow,
} from "@substrate/react"
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import {
  AGENT_KIND,
  applyPackage,
  PACKAGE_DOCUMENT_SUMMARIES,
  PACKAGE_ID,
  PACKAGE_KIND,
  readPackageState,
} from "../package"
import { setPackageInstalled } from "../setupState"
import { NoProviderKey } from "./NoProviderKey"

type Step =
  | { step: "checking" }
  | { step: "ask" }
  | { step: "applying"; first: boolean }
  | { step: "refused"; message: string; problems: string[]; first: boolean }
  | { step: "failed"; words: string }
  | { step: "ready" }

/** Set up: `~/apps` must be in the repository before any screen reads an
 * app. The first install is the owner's to approve; a repository holding an
 * older `~/apps` than this build carries is brought up to it without
 * asking, since the owner approved the package once. */
export function SetupGate(props: { children: ReactNode }) {
  const { client } = useSubstrate()
  const [step, setStep] = useState<Step>({ step: "checking" })

  const apply = useCallback(
    async (first: boolean) => {
      setStep({ step: "applying", first })
      try {
        await applyPackage(client)
        setStep({ step: "ready" })
      } catch (e) {
        if (e instanceof SubstrateError)
          setStep({
            step: "refused",
            message: e.message,
            problems: e.problems,
            first,
          })
        else
          setStep({
            step: "failed",
            words: e instanceof Error ? e.message : String(e),
          })
      }
    },
    [client]
  )

  const run = useCallback(
    (signal?: AbortSignal) =>
      readPackageState(client, signal).then(
        (found) => {
          if (signal?.aborted) return
          if (found.state === "current") setStep({ step: "ready" })
          else if (found.state === "missing") setStep({ step: "ask" })
          else void apply(false)
        },
        (e: unknown) => {
          if (signal?.aborted) return
          setStep({
            step: "failed",
            words:
              e instanceof SubstrateError
                ? e.words
                : e instanceof Error
                  ? e.message
                  : String(e),
          })
        }
      ),
    [client, apply]
  )

  const ctrlRef = useRef<AbortController | null>(null)
  const startRun = useCallback(() => {
    ctrlRef.current?.abort()
    const ctrl = new AbortController()
    ctrlRef.current = ctrl
    void run(ctrl.signal)
  }, [run])

  useEffect(() => {
    startRun()
    return () => {
      ctrlRef.current?.abort()
      ctrlRef.current = null
    }
  }, [startRun])

  const check = () => {
    setStep({ step: "checking" })
    startRun()
  }

  useEffect(() => {
    setPackageInstalled(step.step === "ready")
  }, [step.step])
  useEffect(() => () => setPackageInstalled(false), [])

  if (step.step === "ready") return <>{props.children}</>

  return (
    <div className="mx-auto w-full max-w-2xl pb-16" data-screen="setup">
      <NavBar heading={false} />
      <LargeTitle>Set Up</LargeTitle>
      <div className="px-4">
        {step.step === "checking" || step.step === "applying" ? (
          <div className="flex flex-col items-center gap-3 py-16 text-secondary">
            <Spinner />
            <p className="text-[15px]">
              {step.step === "checking"
                ? "Checking your substrate…"
                : step.first
                  ? `Installing ${PACKAGE_ID}…`
                  : `Updating ${PACKAGE_ID}…`}
            </p>
          </div>
        ) : step.step === "ask" ? (
          <AskToInstall onInstall={() => void apply(true)} />
        ) : step.step === "refused" ? (
          <Section>
            <ProblemBox
              role="alert"
              title={
                step.first
                  ? `Your substrate refused to install ${PACKAGE_ID}`
                  : `Your substrate refused to update ${PACKAGE_ID}`
              }
              message={step.message}
              action={{ title: "Try Again", onClick: check }}
            >
              {step.problems.length > 0 && (
                <ul className="mt-2 list-disc space-y-1 pl-5 text-[15px] break-words">
                  {step.problems.map((p) => (
                    <li key={p}>{p}</li>
                  ))}
                </ul>
              )}
            </ProblemBox>
          </Section>
        ) : (
          <Section>
            <ProblemBox
              role="alert"
              title="Couldn't read your substrate"
              message={step.words}
              action={{ title: "Try Again", onClick: check }}
            />
          </Section>
        )}
      </div>
    </div>
  )
}

const DOCUMENT_LABELS: Record<string, string> = {
  [PACKAGE_KIND]: "Package",
  [AGENT_KIND]: "Agent",
}

function AskToInstall(props: { onInstall: () => void }) {
  return (
    <>
      <p className="mb-6 px-4 text-[17px]">
        Substrate Apps keeps the apps you build in your own repository, each one
        a record, and builds them with an agent of your substrate. It needs a
        package of its own there first, in your repository&rsquo;s local
        namespace: the app kind and the builder agent.
      </p>
      <Section
        header="What it installs"
        footer="Your other records are not changed. The package stays if you disconnect Substrate Apps; you can delete it in your console."
      >
        {PACKAGE_DOCUMENT_SUMMARIES.map((doc) => (
          <VerbatimRow
            key={doc.id}
            label={DOCUMENT_LABELS[doc.kind] ?? "Kind"}
            value={doc.id}
          />
        ))}
      </Section>
      <NoProviderKey className="mb-7" />
      <div className="flex justify-end px-4">
        <BarButton prominent onClick={props.onInstall}>
          Install
        </BarButton>
      </div>
    </>
  )
}
