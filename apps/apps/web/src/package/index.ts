// The ~/apps package: its documents, the app kind as the screens read it,
// and its install. Set up is the one screen that applies it.
export {
  AGENT_KIND,
  APP_KIND,
  BUILDER_AGENTS,
  BUILDER_AGENT_ID,
  BUILDER_MODELS,
  BUILDER_SPEND_CENTS_PER_DAY,
  CHOOSER_AGENT_ID,
  CHOOSER_MODELS,
  DRAFT_KIND,
  builderDocument,
  chooserDocument,
  KIND_KIND,
  PACKAGE_DOCUMENT_SUMMARIES,
  PACKAGE_ID,
  PACKAGE_KIND,
  packageDocuments,
} from "./documents"
export type { VocabularyDocument } from "./documents"
export {
  APP_TOOLS,
  BOOKS_EXAMPLE,
  CHOOSER_PROMPT,
  EXAMPLES,
  READ_TOOLS,
  builderPrompt,
  chosenLibrary,
  toolsFor,
} from "./builder"
export {
  applyPackage,
  declarationMatches,
  ensurePackage,
  readPackageState,
} from "./ensure"
export type { PackageState } from "./ensure"
export { AppKind, appTitle, hasProgram } from "./kinds"
export type { App, AppDraft } from "./kinds"
