import type {
  Library,
  LibraryExtension,
  PromptOptions,
} from "@openuidev/react-lang"

export function extendLibrary(
  base: Library,
  extension: LibraryExtension
): Library {
  // Every library OpenUI ships is made by createLibrary, which gives it
  // extend; one without it could not take the components an app needs.
  if (!base.extend) throw new Error("this component library cannot be extended")
  return base.extend(extension)
}

export function mergePromptOptions(
  own: PromptOptions,
  extra: PromptOptions
): PromptOptions {
  return {
    ...own,
    ...extra,
    additionalRules: [
      ...(own.additionalRules ?? []),
      ...(extra.additionalRules ?? []),
    ],
    examples: [...(own.examples ?? []), ...(extra.examples ?? [])],
  }
}
