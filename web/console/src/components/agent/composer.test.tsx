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

it("keeps a draft while connecting and separates stopping sound, muting, and opting in to speech", () => {
  const onSend = vi.fn()
  const call = {
    muted: false,
    onStop: vi.fn(),
    onMuteToggle: vi.fn(),
    onInterrupt: vi.fn(),
    speech: { on: false, onToggle: vi.fn() },
  }
  const props = { value: "Find it", onChange: vi.fn(), busy: false, onSend }
  const { rerender } = render(
    <Composer {...props} voice={voice({ ...call, phase: "connecting" })} />
  )
  const send = () => screen.getByRole("button", { name: "Send" })
  fireEvent.click(send())
  fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
  expect(onSend).not.toHaveBeenCalled()
  rerender(
    <Composer
      {...props}
      voice={voice({ ...call, phase: "speaking", muted: true })}
    />
  )
  fireEvent.click(screen.getByRole("button", { name: "Interrupt" }))
  expect(call.onInterrupt).toHaveBeenCalledOnce()
  // One setting of the call, beside the others.
  fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
  const speech = screen.getByRole("button", {
    name: /Speak background updates/,
  })
  expect(speech.getAttribute("aria-pressed")).toBe("false")
  fireEvent.click(speech)
  expect(call.speech.onToggle).toHaveBeenCalledOnce()
  expect(call.onMuteToggle).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "Unmute" }))
  expect(call.onMuteToggle).toHaveBeenCalledOnce()
  fireEvent.click(send())
  expect(onSend).toHaveBeenCalledOnce()
  expect(call.onStop).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "Stop" }))
  expect(call.onStop).toHaveBeenCalledOnce()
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

it("offers voice settings, the microphone and Send without starting by itself", () => {
  const onSend = vi.fn()
  const onChange = vi.fn()
  const props = {
    value: "unfinished",
    agentId: "moss",
    busy: false,
    onChange,
    onSend,
    models: [{ id: "m", label: "Claude", providerLabel: "Anthropic" }],
    onPickModel: vi.fn(),
    onPickEffort: vi.fn(),
  }
  const chat = { ...voice(), selected: false }
  const view = render(<Composer {...props} voice={chat} />)
  const pressed = (name: string) =>
    screen.getByRole("button", { name }).getAttribute("aria-pressed")
  expect(pressed("Chat")).toBe("true")
  screen.getByRole("button", { name: /Model for this session/ })
  fireEvent.click(screen.getByRole("button", { name: "Voice" }))
  expect(chat.onSelect).toHaveBeenLastCalledWith(true)

  const chosen = voice()
  view.rerender(<Composer {...props} voice={chosen} />)
  expect(pressed("Voice")).toBe("true")
  // A call takes neither the chat's model nor its effort.
  screen.getByRole("button", { name: /Voice model for this chat, GPT-Live/ })
  expect(
    screen.queryByRole("button", { name: /Model for this session/ })
  ).toBeNull()
  // The setting stays in its place, and says it does not apply.
  fireEvent.click(screen.getByRole("button", { name: "Advanced settings" }))
  expect(
    screen
      .getByRole("button", { name: /effort for this message/ })
      .hasAttribute("disabled")
  ).toBe(true)
  screen.getByText(/These apply to typed chat/)
  expect(chosen.onStart).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: "Start" }))
  expect(chosen.onStart).toHaveBeenCalledOnce()
  expect(onSend).not.toHaveBeenCalled()

  fireEvent.click(screen.getByRole("button", { name: "Chat" }))
  expect(chosen.onSelect).toHaveBeenLastCalledWith(false)
  expect(onSend).not.toHaveBeenCalled()
  expect(onChange).not.toHaveBeenCalled()
  expect(document.activeElement).toBe(screen.getByRole("textbox"))
})

it("sends what is typed in Voice before a call, once a voice model can take it", () => {
  const onSend = vi.fn()
  const chosen = voice()
  const composer = (value: string, model?: typeof LIVE_MODEL) => (
    <Composer
      value={value}
      onChange={vi.fn()}
      onSend={onSend}
      busy={false}
      agentId="moss"
      voice={{ ...chosen, model }}
    />
  )
  const { rerender } = render(composer("Find it"))
  const enter = () =>
    fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
  enter()
  expect(onSend).not.toHaveBeenCalled()
  rerender(composer("", LIVE_MODEL))
  enter()
  expect(onSend).not.toHaveBeenCalled()
  rerender(composer("Find it", LIVE_MODEL))
  enter()
  fireEvent.click(screen.getByRole("button", { name: "Send" }))
  expect(onSend).toHaveBeenCalledTimes(2)
  expect(chosen.onStart).not.toHaveBeenCalled()
})

it("shows a call's work where Interrupt stands, and never a second Stop", () => {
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
  screen.getByText("Working")
  expect(screen.queryByRole("button", { name: "Interrupt" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Stop working" }))
  expect(onStop).toHaveBeenCalledOnce()
  expect(call.onStop).not.toHaveBeenCalled()
  expect(screen.getAllByRole("button", { name: "Stop" })).toHaveLength(1)
})
