/** Who did something, in plain words: "You", an agent by its name, a
 * provider's sync by the provider, the substrate itself. A change and a
 * manager link an actor record by its id (decision 0270), and the name is read
 * from that record (actor-directory.ts). The id is never shortened away: it
 * rides the hover card, and technical mode shows it inline. */

import { actorInfo } from "@/lib/actor-directory"
import type { ActorInfo } from "@/lib/api/actors"
import { CORE_PACKAGE } from "@/lib/api/http"
import { packageDisplayName } from "@/lib/kind-names"

/** The authority shipped providers publish under. */
export const PROVIDERS_AUTHORITY = "providers.substrate.reamde.dev"

export interface ProviderInfo {
  /** The provider's package word (`google`). */
  key: string
  name: string
  letter: string
  /** A CSS colour that reads on both themes. */
  color: string
}

const BRANDS: Record<string, { name?: string; color: string }> = {
  google: { color: "var(--brand-google)" },
  linear: { color: "var(--brand-linear)" },
  github: { name: "GitHub", color: "var(--foreground)" },
  notion: { color: "var(--foreground)" },
  slack: { color: "var(--brand-slack)" },
  slacklive: { name: "Slack live events", color: "var(--brand-slack)" },
  beeper: { color: "var(--brand-beeper)" },
  whoop: { color: "var(--brand-whoop)" },
  applehealth: { color: "var(--brand-applehealth)" },
  firecrawl: { color: "var(--brand-firecrawl)" },
  synci: { color: "var(--brand-synci)" },
  hue: { name: "Philips Hue", color: "var(--brand-hue)" },
  huecloud: { name: "Philips Hue cloud", color: "var(--brand-hue)" },
  switchbot: { color: "var(--brand-switchbot)" },
  aqara: { color: "var(--brand-aqara)" },
  unifi: { color: "var(--brand-unifi)" },
  homekit: { color: "var(--brand-homekit)" },
  matter: { color: "var(--foreground)" },
}

function capitalise(text: string): string {
  return text ? text[0].toUpperCase() + text.slice(1) : text
}

export function providerInfo(key: string): ProviderInfo {
  const brand = BRANDS[key]
  const name = brand?.name ?? packageDisplayName(key)
  return {
    key,
    name,
    letter: name.slice(0, 1).toUpperCase(),
    color: brand?.color ?? "var(--muted-foreground)",
  }
}

/** A kind's provider, when a shipped provider publishes it. */
export function providerOfKind(kind: string): ProviderInfo | undefined {
  const [authority, pkg] = kind.split("/")
  return authority === PROVIDERS_AUTHORITY && pkg
    ? providerInfo(pkg)
    : undefined
}

export type ActorClass =
  "you" | "agent" | "function" | "bundle" | "app" | "engine"

export interface ActorIdentity {
  /** The id of the actor record, "" for a hand named by its identity
   * alone. */
  actor: string
  cls: ActorClass
  /** The plain name the page shows. */
  name: string
  /** The provider a function or bundle acts for. */
  provider?: ProviderInfo
  /** One sentence for the hover card. */
  description: string
  /** The declaration record behind the actor, where it has one. */
  record?: { kind: string; id: string }
  /** True once the code or approval behind the actor is gone. */
  disabled?: boolean
}

/** A provider function's name: `synccontacts` → "Google Contacts sync",
 * `linearsync` → "Linear sync". An adapter (`adaptwhoop`) writes what the
 * provider said into the shared kinds, so it goes by the provider's name. */
function functionName(provider: ProviderInfo, name: string): string {
  if (name === `adapt${provider.key}`) return provider.name
  const own = name.startsWith(provider.key)
    ? name.slice(provider.key.length)
    : name
  if (!own.startsWith("sync") && !own.endsWith("sync"))
    return `${provider.name} ${own}`
  const subject = own.startsWith("sync") ? own.slice(4) : own.slice(0, -4)
  return subject
    ? `${provider.name} ${capitalise(subject)} sync`
    : `${provider.name} sync`
}

/** An agent's name as a person reads it: the local name, camelCase split into
 * words, the first capitalised (`substrateEditor` → "Substrate editor"). The
 * id stays the identity; this is a label. */
export function agentName(id: string): string {
  const local = id.slice(Math.max(id.lastIndexOf("/"), id.lastIndexOf(":")) + 1)
  const spaced = local
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .replace(/[-_]+/g, " ")
    .toLowerCase()
  return capitalise(spaced.trim() || id)
}

/** The identity of an agent, from the agent's own identity
 * (`<authority>/<package>/<name>`). */
export function agentIdentity(identity: string, actor = ""): ActorIdentity {
  return {
    actor,
    cls: "agent",
    name: agentName(identity),
    description: "One of your agents.",
    record: { kind: `${CORE_PACKAGE}/agent`, id: identity },
  }
}

/** The identity of a function, from the function's own identity
 * (`<authority>/<package>/<name>`). */
export function functionIdentity(identity: string, actor = ""): ActorIdentity {
  const [authority, pkg, name] = identity.split("/")
  const provider =
    authority === PROVIDERS_AUTHORITY && pkg ? providerInfo(pkg) : undefined
  return {
    actor,
    cls: "function",
    name: provider
      ? functionName(provider, name ?? identity)
      : (name ?? identity),
    provider,
    description: provider
      ? `Runs for ${provider.name}, a provider you added.`
      : "One of your tools.",
    record: { kind: `${CORE_PACKAGE}/function`, id: identity },
  }
}

/** The identity of a package's own installs, from the package's identity
 * (`<authority>/<package>`). */
export function packageIdentity(identity: string, actor = ""): ActorIdentity {
  if (identity === CORE_PACKAGE) {
    return {
      actor,
      cls: "bundle",
      name: "Substrate",
      description: "The substrate's own built-in package.",
    }
  }
  const [authority, pkg] = identity.split("/")
  const provider =
    authority === PROVIDERS_AUTHORITY && pkg ? providerInfo(pkg) : undefined
  return {
    actor,
    cls: "bundle",
    name: provider ? provider.name : packageDisplayName(pkg ?? identity),
    provider,
    description: provider
      ? "A provider you added."
      : "A package this repository installed.",
    record: { kind: `${CORE_PACKAGE}/package`, id: identity },
  }
}

/** The identity an actor record describes. */
export function identityOfActor(info: ActorInfo): ActorIdentity {
  const disabled = info.disabled || undefined
  switch (info.type) {
    case "system":
      return {
        actor: info.id,
        cls: "engine",
        name: "Substrate",
        description:
          "The substrate itself: merges, schedules and housekeeping.",
      }
    case "app":
      // An app whose access went to this device is one actor: nothing tells
      // two programs on the owner's device apart (decision 0209).
      return info.publisher === "local"
        ? {
            actor: info.id,
            cls: "app",
            name: "An app on this device",
            description:
              "An app you approved that runs on your device. Nothing confirms which program it is. Settings, under Apps, lists it.",
            disabled,
          }
        : {
            actor: info.id,
            cls: "app",
            name: info.publisher || info.name,
            description: "An app you approved. Settings, under Apps, lists it.",
            disabled,
          }
    case "agent":
      return { ...agentIdentity(info.link ?? info.name, info.id), disabled }
    case "function":
      return { ...functionIdentity(info.link ?? info.name, info.id), disabled }
    case "package":
      return { ...packageIdentity(info.link ?? info.name, info.id), disabled }
    case "person":
      return {
        actor: info.id,
        cls: "you",
        name: "You",
        description: "You, signed in.",
      }
  }
}

/** The identity of the actor record an id links, read from the directory. An
 * id the directory does not hold yet reads as an actor of no known kind, and
 * keeps its id. */
export function actorIdentity(actor: string): ActorIdentity {
  const info = actorInfo(actor)
  if (info) return identityOfActor(info)
  return {
    actor,
    cls: "engine",
    name: "An actor",
    description: "An actor this console has not read.",
  }
}
