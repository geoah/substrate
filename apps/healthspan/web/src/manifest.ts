import { packageDetail, webManifest } from "@substrate/react"

/** The packages and scopes app.json names, in its order: the approval
 * installs the three packages at these versions or later (a test holds this
 * to app.json). */
export const PACKAGES = [
  ["substrate.reamde.dev/healthspan", 1],
  ["substrate.reamde.dev/health", 5],
  ["substrate.reamde.dev/labconversion", 1],
] as const

export const SCOPES = [
  "write:substrate.reamde.dev/healthspan/*",
  "write:substrate.reamde.dev/health/labreport",
  "write:substrate.reamde.dev/health/labresult",
  "write:substrate.reamde.dev/health/patient",
  "write:substrate.reamde.dev/health/organization",
  "write:substrate.reamde.dev/health/encounter",
  "write:substrate.reamde.dev/health/condition",
  "write:substrate.reamde.dev/health/allergy",
  "write:substrate.reamde.dev/health/immunization",
  "write:substrate.reamde.dev/health/medicationrequest",
  "write:substrate.reamde.dev/health/medicationdispense",
  "write:substrate.reamde.dev/health/appointment",
  "write:substrate.reamde.dev/health/referral",
  "write:substrate.reamde.dev/health/document",
  "write:substrate.reamde.dev/health/communication",
  "read:substrate.reamde.dev/health/*",
  "write:substrate.reamde.dev/observations/source",
  "write:substrate.reamde.dev/observations/sourcelink",
  "read:substrate.reamde.dev/observations/*",
  "read:substrate.reamde.dev/core/contact",
  "read:substrate.reamde.dev/core/setting",
]

export const manifest = webManifest({
  id: "healthspan",
  name: "Substrate Healthspan",
  scopes: SCOPES,
  details: PACKAGES.map(([name, version]) => packageDetail(name, version)),
  packageNames: {
    "substrate.reamde.dev/healthspan": "Healthspan",
    "substrate.reamde.dev/health": "Health",
    "substrate.reamde.dev/labconversion": "Lab unit conversion",
  },
  softwareVersion: __APP_VERSION__,
})
