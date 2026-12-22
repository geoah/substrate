// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { Composer } from "./composer"

afterEach(cleanup)

it("keeps a draft while connecting and separates stopping sound, muting, and opting in to speech", () => {
  const onSend = vi.fn()
  const onVoiceInterrupt = vi.fn()
  const onVoiceMuteToggle = vi.fn()
  const onVoiceSpeechToggle = vi.fn()
  const props = {
    value: "Find it",
    onChange: vi.fn(),
    busy: false,
    voiceActive: true,
    onSend,
    onVoiceInterrupt,
    onVoiceMuteToggle,
    onVoiceSpeechToggle,
  }
  const { rerender } = render(<Composer {...props} voicePhase="connecting" />)
  const send = () => screen.getByRole("button", { name: "Send" })
  fireEvent.click(send())
  fireEvent.keyDown(screen.getByRole("textbox"), { key: "Enter" })
  expect(onSend).not.toHaveBeenCalled()
  rerender(<Composer {...props} voicePhase="speaking" voiceMuted />)
  fireEvent.click(screen.getByRole("button", { name: "Interrupt" }))
  expect(onVoiceInterrupt).toHaveBeenCalledOnce()
  const speech = screen.getByRole("button", {
    name: /Speak background updates/,
  })
  expect(speech.getAttribute("aria-pressed")).toBe("false")
  fireEvent.click(speech)
  expect(onVoiceSpeechToggle).toHaveBeenCalledOnce()
  expect(onVoiceMuteToggle).not.toHaveBeenCalled()
  fireEvent.click(send())
  expect(onSend).toHaveBeenCalledOnce()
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

it("switches between chat and live voice without sending the draft", () => {
  const onVoiceToggle = vi.fn(),
    onSend = vi.fn(),
    onChange = vi.fn()
  const props = {
    value: "unfinished",
    agentId: "moss",
    busy: false,
    onChange,
    onSend,
    voiceAvailable: true,
    onVoiceToggle,
  }
  const view = render(<Composer {...props} />)
  expect(
    screen.getByRole("button", { name: "Chat" }).getAttribute("aria-pressed")
  ).toBe("true")
  fireEvent.click(screen.getByText("Voice"))
  expect(onVoiceToggle).toHaveBeenCalledTimes(1)
  view.rerender(<Composer {...props} voiceActive />)
  expect(
    screen.getByRole("button", { name: "Voice" }).getAttribute("aria-pressed")
  ).toBe("true")
  fireEvent.click(screen.getByText("Chat"))
  expect(onVoiceToggle).toHaveBeenCalledTimes(2)
  expect(onSend).not.toHaveBeenCalled()
  expect(onChange).not.toHaveBeenCalled()
  expect(document.activeElement).toBe(screen.getByRole("textbox"))
})

it("says whose plan a model runs on", () => {
  render(
    <Composer
      value="Hi"
      onChange={vi.fn()}
      busy={false}
      onSend={vi.fn()}
      agentId="substrate.reamde.dev/assistant/coder"
      models={[
        {
          id: "credits",
          label: "Claude Sonnet",
          providerLabel: "Claude Work",
          accountLabel: "Acme",
          billingLabel: "Plan credits",
          available: true,
        },
        {
          id: "keyless",
          label: "GPT-5",
          providerLabel: "OpenAI",
          available: false,
        },
      ]}
      onPickModel={vi.fn()}
    />
  )
  fireEvent.click(
    screen.getByRole("button", { name: /Model for this session/i })
  )
  expect(screen.getByText("Claude Work · Acme · Plan credits")).toBeTruthy()
  expect(screen.getByText("OpenAI · no key")).toBeTruthy()
})

it("says whose subscription a model runs on, and why it cannot", () => {
  render(
    <Composer
      value="Hi"
      onChange={vi.fn()}
      busy={false}
      onSend={vi.fn()}
      agentId="substrate.reamde.dev/assistant/coder"
      models={[
        {
          id: "sub-astra",
          label: "GPT-6.3 Astra",
          providerLabel: "ChatGPT Work",
          accountLabel: "w@example.com · Work Org",
          billingLabel: "Subscription",
          available: true,
        },
        {
          id: "sub-revoked",
          label: "GPT-5",
          providerLabel: "ChatGPT Personal",
          unavailableReason: "revoked",
          available: false,
        },
      ]}
      onPickModel={vi.fn()}
    />
  )
  fireEvent.click(
    screen.getByRole("button", { name: /Model for this session/i })
  )
  expect(
    screen.getByText(/ChatGPT Work · w@example\.com · Work Org · Subscription/)
  ).toBeTruthy()
  expect(screen.getByText(/ChatGPT Personal · revoked/)).toBeTruthy()
})
