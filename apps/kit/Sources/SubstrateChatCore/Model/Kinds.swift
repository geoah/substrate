import Foundation
import SubstrateCore

/// The kinds this app reads and writes, each named in full on every surface
/// (decision 0101). The agent row is core's; the runtime rows it produces are
/// the seeded `llm` package's (decision 0077).
enum Kinds {
    static let core = "substrate.reamde.dev/core"
    static let llm = "substrate.reamde.dev/llm"
    static let agent = "\(core)/agent"
    /// A function's declaration. A tool call's `callable` is the record
    /// path of the function or the agent it ran (decision 0270).
    static let function = "\(core)/function"
    /// A kind's own declaration, as a `vocabulary` call's documents name it.
    static let kind = "\(core)/kind"
    static let request = "\(core)/recordpatchrequest"
    static let provider = "\(llm)/provider"
    /// One model a provider row offers; an agent's `runsOn` names these
    /// (decision record 0242).
    static let model = "\(llm)/model"
    static let thread = "\(llm)/thread"
    static let message = "\(llm)/message"
    static let interaction = "\(llm)/interaction"
    /// How far one person has read one thread (decision record 0313).
    static let threadMark = "\(llm)/threadmark"
    /// A call an agent made to a function that waits for the owner's
    /// approval (decision record 0254).
    static let approval = "\(llm)/approval"
    /// What the owner keeps for their assistants: a standing fact about
    /// them, and a standing instruction to one agent (decision 0241).
    static let memory = "\(llm)/memory"
    static let instruction = "\(llm)/instruction"
    /// The owner's repository-wide settings for one agent: its chat model,
    /// its live voice, its budgets. One per agent, the engine reading the
    /// first by id where an import left several.
    static let agentOverride = "\(llm)/agentoverride"
    /// The interaction kind before record 0077 moved it out of core: a
    /// stamp written then still spells it, and must still find its card.
    static let interactionBeforeMove = "\(core)/interaction"
}
