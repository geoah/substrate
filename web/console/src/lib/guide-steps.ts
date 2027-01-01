export function isProject(
  step: unknown
): step is "collection" | "watch" | "view" | "function" {
  return (
    step === "collection" ||
    step === "view" ||
    step === "function" ||
    step === "watch"
  )
}

export function isCourse(
  step: unknown
): step is "beginner" | "intermediate" | "advanced" {
  return step === "beginner" || step === "intermediate" || step === "advanced"
}

export function guideTitle(step: unknown) {
  return isProject(step)
    ? "Build with Moss"
    : isCourse(step)
      ? "Learn by doing"
      : "Getting started"
}
