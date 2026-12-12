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
