export interface AudioHandle {
  enqueuePCM16: (pcm: Uint8Array, epoch: number) => void
  flushPlayback: (nextEpoch: number) => void
  /** Opens the microphone the first time it is unmuted: a promise while it
   * does, which rejects where the browser refuses it. */
  setMuted: (muted: boolean) => void | Promise<void>
  stop: () => Promise<void>
}

const openMicrophone = () =>
  navigator.mediaDevices.getUserMedia({
    audio: {
      channelCount: 1,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
    },
  })

export async function openVoiceAudio(callbacks: {
  /** Plays without opening the microphone, until it is unmuted. */
  muted?: boolean
  onCapturePCM: (pcm: Uint8Array) => void
  onLevels: (l: {
    epoch: number
    captureRms: number
    playbackRms: number
    playedMs: number
    playing: boolean
  }) => void
}): Promise<AudioHandle> {
  let stream = callbacks.muted ? undefined : await openMicrophone()
  let context: AudioContext | undefined
  try {
    const ctx = new window.AudioContext()
    context = ctx
    if (ctx.state === "suspended") {
      await ctx.resume()
    }
    // The console's script-src allows only same-origin scripts. Keep the
    // processor out of blob: and data: URLs even in a production build.
    const moduleURL = new URL("./voice-processor.js?no-inline", import.meta.url)
    await ctx.audioWorklet.addModule(moduleURL.href)
    const node = new AudioWorkletNode(ctx, "substrate-voice", {
      numberOfInputs: 1,
      numberOfOutputs: 1,
      outputChannelCount: [1],
    })
    node.port.onmessage = (e: MessageEvent<unknown>) => {
      const m = e.data as
        | { type: "pcm"; buffer: ArrayBuffer }
        | {
            type: "levels"
            epoch: number
            captureRms: number
            playbackRms: number
            playedMs: number
            playing: boolean
          }
        | null
      if (!m || typeof m !== "object") return
      if (m.type === "pcm") {
        callbacks.onCapturePCM(new Uint8Array(m.buffer))
      } else if (m.type === "levels") {
        callbacks.onLevels(m)
      }
    }
    let source = stream && ctx.createMediaStreamSource(stream)
    source?.connect(node)
    node.connect(ctx.destination)
    let opening: Promise<void> | undefined
    let wanted = callbacks.muted ?? false
    let stopped = false
    const mute = (muted: boolean) =>
      node.port.postMessage({ type: "mute", muted })
    const unmuteFirst = async () => {
      const opened = await openMicrophone()
      const release = () => {
        for (const t of opened.getTracks()) t.stop()
      }
      if (stopped) return release()
      try {
        const input = ctx.createMediaStreamSource(opened)
        input.connect(node)
        source = input
      } catch (error) {
        release()
        throw error
      }
      stream = opened
      // It may have been muted again while the browser asked.
      mute(wanted)
    }
    return {
      enqueuePCM16(pcm, epoch) {
        const copy = new Uint8Array(pcm)
        const int16 = new Int16Array(
          copy.buffer,
          copy.byteOffset,
          Math.floor(copy.byteLength / 2)
        )
        node.port.postMessage({ type: "enqueue", pcm: int16, epoch }, [
          int16.buffer,
        ])
      },
      flushPlayback(nextEpoch) {
        node.port.postMessage({ type: "flush", epoch: nextEpoch })
      },
      setMuted(muted) {
        wanted = muted
        if (muted || stream) return mute(muted)
        opening ??= unmuteFirst().finally(() => {
          opening = undefined
        })
        return opening
      },
      async stop() {
        stopped = true
        node.port.onmessage = null
        for (const t of stream?.getTracks() ?? []) t.stop()
        node.disconnect()
        source?.disconnect()
        await ctx.close()
      },
    }
  } catch (error) {
    for (const track of stream?.getTracks() ?? []) track.stop()
    await context?.close().catch(() => {})
    throw error
  }
}
