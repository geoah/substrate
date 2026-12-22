export { SubstrateClient } from "./client"
export type { Query, RequestOptions } from "./client"
export type {
  AggregateAnswer,
  AggregateBucket,
  AggregateBudget,
  AggregateDownsample,
  AggregateFilter,
  AggregateForm,
  AggregateFrom,
  AggregateGroup,
  AggregateGroupKey,
  AggregateMetricRead,
  AggregateOptions,
  AggregateProperty,
  AggregateRange,
  AggregateRecordSources,
  AggregateRecordsBucket,
  AggregateReducer,
  AggregateRequest,
  AggregateRolling,
  AggregateRollingReducer,
  AggregateRow,
  AggregateSources,
  AggregateValue,
} from "./aggregate"
export {
  SubstrateError,
  describe,
  failure,
  isNetworkError,
  retryAfterSeconds,
} from "./errors"
export type { ProblemDetail } from "./errors"
export {
  booleanProp,
  numberProp,
  parseReference,
  recordKey,
  referencePath,
  refProp,
  stringProp,
} from "./records"
export type {
  ListQuery,
  RecordPage,
  RecordReference,
  SubstrateRecord,
} from "./records"
export { defineKind, parseKind } from "./kinds"
export type { Kind, KindCodec, KindInfo, KindName } from "./kinds"
export { follow, parseWatchFrame } from "./watch"
export type {
  FollowOptions,
  WatchCursor,
  WatchEvent,
  WatchFrame,
  WatchRow,
} from "./watch"
export { derivedUUID, uuidv7 } from "./ids"
export {
  boundTrait,
  kindStatus,
  lifecycleTrait,
  moveTo,
  movesFrom,
  renames,
  standing,
} from "./status"
export type { KindStatus, Standing } from "./status"
export { comparePositions, positionAfter, positionBetween } from "./position"
export {
  NotASubstrate,
  ServerTooOld,
  hasFeature,
  inspectServer,
  isLoopback,
  locate,
  originOf,
  parseSubstrateTXT,
  probe,
  recordServer,
} from "./discovery"
export type {
  AuthorizationServerMetadata,
  LocatedServer,
  ServerDocument,
  ServerFeature,
} from "./discovery"
export {
  compareServerVersions,
  displayServerVersion,
  formatServerVersion,
  isRelease,
  judgeServer,
  parseServerVersion,
} from "./version"
export type { ServerRequirement, ServerVerdict, ServerVersion } from "./version"
export {
  blockServerUpdate,
  setupActionsNeedingApproval,
} from "./authorizations"
export type {
  AuthorizationBlock,
  AuthorizationCheck,
  AuthorizationCheckResult,
  AuthorizationDetail,
  AuthorizationSetup,
} from "./authorizations"
export {
  VoiceClient,
  INITIAL_VOICE_SNAPSHOT,
  fetchVoiceCapabilities,
  visibleVoiceWork,
} from "./voice/client"
export type {
  VoiceClientOptions,
  VoiceClientSnapshot,
  VoicePhase,
  VoiceWork,
} from "./voice/client"
export type {
  VoiceAgentCapability,
  VoiceCapabilitiesResponse,
  VoiceClientTool,
  VoicePendingApproval,
  VoiceProviderCapability,
  VoiceTranscriptEntry,
} from "./voice/protocol"
