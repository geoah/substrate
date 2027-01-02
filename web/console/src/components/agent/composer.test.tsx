// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { Composer, type ComposerVoice } from "./composer"

afterEach(cleanup)

const LIVE_MODEL = {
  id: "openai/gpt-live-1.2",
  provider: "openai",
  model: "gpt-live-1.2",
  label: "GPT-Live 1.2",
  providerLabel: "OpenAI",
  available: true,
  agentDefault: false,
}

function voice(call?: ComposerVoice["call"]) {
  return {
    selected: true,
    onSelect: vi.fn(),
    models: [LIVE_MODEL],
    model: LIVE_MODEL,
    onPickModel: vi.fn(),
    onStart: vi.fn(),
    call,
  }
}

it("gives a call one row of buttons, and nothing to type in", () => {
  const call = {
    muted: false,
    onStop: vi.fn(),
    onMuteToggle: vi.fn(),
    onInterrupt: vi.fn(),
    speech: { on: false, onToggle: vi.fn() },
  }
  const props = {
    value: "Find it",
    agentId: "moss",
    onChange: vi.fn(),
    busy: false,
    onSend: vi.fn(),
  }
  const button = (name: string) =>
    screen.getByRole<HTMLButtonElement>("button", { name })
  const { rerender } = render(
    <Composer {...props} voice={voice({ ...call, phase: "connecting" })} />
  )
  expect(screen.queryByRole("textbox")).toBeNull()
  expect(screen.queryByRole("button", { name: "Send" })).toBeNull()
  expect(button("Mute").disabled).toBe(true)
  screen.getByText("Connecting…")
  fireEvent.click(button("Cancel"))
  expect(call.onStop).toHaveBeenCalledOnce()

  // The same buttons in the same order, whatever the call does.
  const names = () =>
    screen
      .getAllByRole("button")
      .map((el) => el.getAttribute("aria-label") ?? el.textContent)
  const phases = ["listening", "thinking", "working", "speaking"] as const
  for (const phase of phases) {
    rerender(
      <Composer
        {...props}
        voice={voice({ ...call, phase, muted: phase === "speaking" })}
      />
    )
    expect(names()).toEqual([
      "Chat",
      "Voice",
      "Voice model for this chat, GPT-Live 1.2",
      "Spoken updates",
      "Interrupt",
      "Mute",
      "End voice",
    ])
    expect(button("Interrupt").disabled).toBe(phase !== "speaking")
  }
  screen.getByText("Moss is speaking")
  expect(button("Mute").getAttribute("aria-pressed")).toBe("true")
  fireEvent.click(button("Interrupt"))
  expect(call.onInterrupt).toHaveBeenCalledOnce()
  fireEvent.click(button("Mute"))
  expect(call.onMuteToggle).toHaveBeenCalledOnce()
  fireEvent.click(button("Spoken updates"))
  expect(call.speech.onToggle).toHaveBeenCalledOnce()
  expect(call.onStop).toHaveBeenCalledOnce()
  fireEvent.click(button("End voice"))
  expect(call.onStop).toHaveBeenCalledTimes(2)
  expect(props.onSend).not.toHaveBeenCalled()
})

it("keeps the model visible and puts reasoning and sandbox choices under Advanced", () => {
  const onPickModel = vi.fn()
  const onPickReasoningEffort = vi.fn()
  const onPickEnvironment = vi.fn()
  const onCreateAgent = vi.fn()

  const { rerender } = render(
    <Composer
      value="Fix bug"
      onChange={vi.fn()}
      busy={false}
      onSend={vi.fn()}
      agentId="substrate.reamde.dev/assistant/coder"
      agents={["substrate.reamde.dev/assistant/coder"]}
      onPickAgent={vi.fn()}
      onCreateAgent={onCreateAgent}
      models={[
        {
          id: "m-sonnet",
          label: "Claude Sonnet",
          providerLabel: "Anthropic",
          available: true,
        },
        {
          id: "m-nokey",
          label: "GPT-5",
          providerLabel: "OpenAI",
          available: false,
        },
      ]}
      onPickModel={onPickModel}
      onPickReasoningEffort={onPickReasoningEffort}
      environments={[
        { id: "env-a", label: "Worker A", detail: "team/app@main" },
      ]}
      onPickEnvironment={onPickEnvironment}
      canDisableSandbox
    />
  )

  fireEvent.click(screen.getByRole("button", { name: /Coder/i }))
  fireEvent.click(screen.getByRole("menuitem", { name: /New agent/i }))
  expect(onCreateAgent).toHaveBeenCalledOnce()

  fireEvent.click(
    screen.getByRole("button", { name: /Model for this session/i })
  )
  const disabledModel = screen.getByRole("menuitemradio", { name: /GPT-5/i })
  expect(disabledModel.getAttribute("aria-disabled")).toBe("true")
  fireEvent.click(screen.getByRole("menuitemradio", { name: /Claude Sonnet/i }))
  expect(onPickModel).toHaveBeenCalledWith("m-sonnet")

  expect(
    screen.queryByRole("button", { name: /Environment for this session/i })
  ).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
  fireEvent.click(screen.getByRole("button", { name: /Reasoning effort/i }))
  fireEvent.click(screen.getByRole("menuitemradio", { name: "High" }))
  expect(onPickReasoningEffort).toHaveBeenCalledWith("high")

  fireEvent.click(
    screen.getByRole("button", { name: /Environment for this session/i })
  )
  fireEvent.click(screen.getByRole("menuitemradio", { name: /Worker A/i }))
  expect(onPickEnvironment).toHaveBeenCalledWith("env-a")

  fireEvent.click(
    screen.getByRole("button", { name: /Environment for this session/i })
  )
  fireEvent.click(screen.getByRole("menuitemradio", { name: /No sandbox/i }))
  expect(onPickEnvironment).toHaveBeenLastCalledWith("@none")
  expect(screen.queryByText("Accounts")).toBeNull()
  // Existing threads omit model/environment/accounts pickers while retaining reasoning between turns.
  rerender(
    <Composer
      value="Next turn"
      onChange={vi.fn()}
      busy={false}
      onSend={vi.fn()}
      agentId="substrate.reamde.dev/assistant/coder"
      onPickReasoningEffort={onPickReasoningEffort}
    />
  )
  expect(
    screen.queryByRole("button", { name: /Model for this session/i })
  ).toBeNull()
  expect(
    screen.queryByRole("button", { name: /Environment for this session/i })
  ).toBeNull()
  expect(
    screen.queryByRole("button", { name: /Accounts for this session/i })
  ).toBeNull()
  if (!screen.queryByRole("button", { name: /Reasoning effort/i }))
    fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
  expect(screen.getByRole("button", { name: /Reasoning effort/i })).toBeTruthy()
})

it.each([
  [false, [{ id: "env-a", label: "Worker A" }], "Any granted"],
  [true, [{ id: "env-a", label: "Worker A" }], "Agent chooses"],
  [true, [], "Any granted"],
])("names who picks the sandbox (%s, %o)", (agentChooses, envs, label) => {
  render(
    <Composer
      value=""
      onChange={vi.fn()}
      busy={false}
      onSend={vi.fn()}
      agentId="moss"
      environments={envs}
      onPickEnvironment={vi.fn()}
      agentChoosesSandbox={agentChooses}
    />
  )
  fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
  fireEvent.click(
    screen.getByRole("button", {
      name: `Environment for this session, ${label}`,
    })
  )
  expect(
    screen
      .getByRole("menuitemradio", { name: new RegExp(`^${label}`) })
      .getAttribute("aria-checked")
  ).toBe("true")
})

it("puts the microphone in Send's place without starting by itself", () => {
  const props = {
    value: "unfinished",
    agentId: "moss",
    busy: false,
    onChange: vi.fn(),
    onSend: vi.fn(),
    models: [{ id: "m", label: "Claude", providerLabel: "Anthropic" }],
    onPickModel: vi.fn(),
    onPickEffort: vi.fn(),
  }
  const chat = { ...voice(), selected: false }
  const view = render(<Composer {...props} voice={chat} />)
  const pressed = (name: string) =>
    screen.getByRole("button", { name }).getAttribute("aria-pressed")
  const last = () => screen.getAllByRole("button").at(-1)
  expect(pressed("Chat")).toBe("true")
  expect(last()).toBe(screen.getByRole("button", { name: "Send" }))
  screen.getByRole("button", { name: /Model for this session/ })
  screen.getByRole("button", { name: "Advanced settings" })
  fireEvent.click(screen.getByRole("button", { name: "Voice" }))
  expect(chat.onSelect).toHaveBeenLastCalledWith(true)

  const chosen = voice()
  view.rerender(<Composer {...props} voice={chosen} />)
  expect(pressed("Voice")).toBe("true")
  expect(screen.queryByRole("textbox")).toBeNull()
  // A call takes neither the chat's model nor its effort.
  screen.getByRole("button", { name: /Voice model for this chat, GPT-Live/ })
  expect(
    screen.queryByRole("button", { name: /Model for this session/ })
  ).toBeNull()
  expect(screen.queryByRole("button", { name: "Advanced settings" })).toBeNull()
  const start = screen.getByRole("button", { name: "Start talking" })
  expect(last()).toBe(start)
  expect(chosen.onStart).not.toHaveBeenCalled()
  fireEvent.click(start)
  expect(chosen.onStart).toHaveBeenCalledOnce()

  fireEvent.click(screen.getByRole("button", { name: "Chat" }))
  expect(chosen.onSelect).toHaveBeenLastCalledWith(false)
  view.rerender(<Composer {...props} voice={chat} />)
  // The draft waited, and the cursor is back in it.
  const box = screen.getByRole<HTMLTextAreaElement>("textbox")
  expect(box.value).toBe("unfinished")
  expect(document.activeElement).toBe(box)
  expect(props.onSend).not.toHaveBeenCalled()
  expect(props.onChange).not.toHaveBeenCalled()
})

it("says why no call can start, where the text box was", () => {
  const props = {
    value: "",
    agentId: "moss",
    busy: false,
    onChange: vi.fn(),
    onSend: vi.fn(),
  }
  const start = () =>
    screen.getByRole<HTMLButtonElement>("button", { name: "Start talking" })
  const { rerender } = render(<Composer {...props} queues voice={voice()} />)
  screen.getByText("Moss is still working.")
  expect(start().disabled).toBe(true)
  rerender(<Composer {...props} voice={{ ...voice(), model: undefined }} />)
  screen.getByText("No voice model is set up.")
  expect(start().disabled).toBe(true)
  rerender(<Composer {...props} voice={voice()} />)
  screen.getByText("Press the microphone to start.")
  expect(start().disabled).toBe(false)
})

it("stops a call's work where Interrupt stands, and never the call", () => {
  const onStop = vi.fn()
  const call = {
    phase: "working" as const,
    muted: false,
    onStop: vi.fn(),
    onMuteToggle: vi.fn(),
    onInterrupt: vi.fn(),
  }
  render(
    <Composer
      value=""
      onChange={vi.fn()}
      onSend={vi.fn()}
      busy={false}
      agentId="moss"
      onStop={onStop}
      voice={voice(call)}
    />
  )
  screen.getByText("Moss is working")
  expect(screen.queryByRole("button", { name: "Interrupt" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Stop working" }))
  expect(onStop).toHaveBeenCalledOnce()
  expect(call.onStop).not.toHaveBeenCalled()
  screen.getByRole("button", { name: "End voice" })
})

it("shows target, model, and mode pickers for external agents and hides native controls", () => {
  render(
    <Composer
      value="Run checks"
      onChange={vi.fn()}
      onSend={vi.fn()}
      busy={false}
      agentId="ext.test.dev/ext/t3"
      externalMode
      externalTargets={[
        { id: "tgt-1", label: "demo-repo", detail: "workstation" },
      ]}
      externalTarget="tgt-1"
      onPickExternalTarget={vi.fn()}
      externalModels={[
        { id: "opus", label: "Claude Opus", providerLabel: "Anthropic" },
      ]}
      externalModel="opus"
      onPickExternalModel={vi.fn()}
      externalModes={[{ id: "worktree", label: "Worktree" }]}
      externalSessionMode="worktree"
      onPickExternalMode={vi.fn()}
      onPickReasoningEffort={vi.fn()}
      onPickEffort={vi.fn()}
      onPickAutonomy={vi.fn()}
      onPickEnvironment={vi.fn()}
    />
  )
  screen.getByRole("button", { name: "Target, demo-repo" })
  screen.getByRole("button", { name: "Model for this session, Claude Opus" })
  screen.getByRole("button", { name: "Mode, Worktree" })
  expect(screen.queryByRole("button", { name: "Advanced settings" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Voice" })).toBeNull()
})
