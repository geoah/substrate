/** What agents scheduled (`core/scheduledaction`): the two lists the
 * Scheduled page shows, and the two changes it makes. The engine starts,
 * repeats and ends a schedule, and refuses an owner any change of its state
 * but to stop it. */

import { patchRecord, recordsQueryOptions } from "./records"
import type { SubstrateRecord } from "./types"
import {
  CORE_AUTHORITY,
  CORE_PACKAGE_NAME,
  SCHEDULED_ACTION_KIND,
} from "@/lib/core-kinds"
import {
  ACTIVE_STATES,
  ENDED_STATES,
  type ScheduledAction,
} from "@/lib/scheduled"

/** The most a repository may have scheduled at once, so one page is all of
 * them. */
export const ACTIVE_WINDOW = 200

/** How many ended ones are read at first, and the most one page may hold. */
export const ENDED_STEP = 50
export const ENDED_MAX = 500

/** The key both lists start with, for a watch or a change to re-read them. */
export const SCHEDULED_KEY = ["records", [SCHEDULED_ACTION_KIND]] as const

function scheduledQueryOptions(states: readonly string[], first: number) {
  return recordsQueryOptions({
    kinds: [SCHEDULED_ACTION_KIND],
    filter: { properties: { state: { in: [...states] } } },
    orderBy: "updatedAt:desc",
    first,
    // Its chat's title, in the same read.
    expand: ["originThread"],
  })
}

export const activeScheduledQueryOptions = () =>
  scheduledQueryOptions(ACTIVE_STATES, ACTIVE_WINDOW)

export const endedScheduledQueryOptions = (first: number) =>
  scheduledQueryOptions(ENDED_STATES, first)

function change(
  action: ScheduledAction,
  properties: Record<string, unknown>
): Promise<SubstrateRecord> {
  return patchRecord(
    CORE_AUTHORITY,
    CORE_PACKAGE_NAME,
    "scheduledaction",
    action.id,
    { properties, ifVersion: action.version }
  )
}

/** Holds a schedule, or lets it go on. One that is overdue when it goes on
 * runs at once. */
export const pauseScheduled = (action: ScheduledAction, paused: boolean) =>
  change(action, { enabled: !paused })

/** Ends a schedule for good, as its agent's own `cancel` does. */
export const stopScheduled = (action: ScheduledAction) =>
  change(action, { state: "canceled", enabled: false })
