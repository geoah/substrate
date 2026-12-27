// @vitest-environment jsdom
import { QueryClient, QueryObserver } from "@tanstack/react-query"
import { it, expect, vi } from "vitest"
import { ApiError } from "./types"
import { resumeReads } from "./retry"

it("recovers interrupted active reads on wake even with fresh cached data", async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: 0, staleTime: Infinity } },
  })
  const stop = resumeReads(client)
  const read = vi
    .fn()
    .mockRejectedValueOnce(new ApiError("network", "Load failed", 0))
    .mockResolvedValue("back")
  const refused = vi
    .fn()
    .mockRejectedValue(new ApiError("auth", "expired", 401))
  const a = new QueryObserver(client, {
    queryKey: ["read"],
    queryFn: read,
    initialData: "cached",
  })
  const b = new QueryObserver(client, { queryKey: ["auth"], queryFn: refused })
  const offA = a.subscribe(() => {})
  const offB = b.subscribe(() => {})
  try {
    await Promise.all([a.refetch(), b.refetch()])
    expect(a.getCurrentResult().data).toBe("cached")
    window.dispatchEvent(new Event("pageshow"))
    window.dispatchEvent(new Event("online"))
    await vi.waitFor(() => expect(a.getCurrentResult().data).toBe("back"))
    expect(read).toHaveBeenCalledTimes(2)
    expect(refused).toHaveBeenCalledTimes(1)
  } finally {
    offA()
    offB()
    stop()
    client.clear()
  }
})

it("recovers a read rejected after wake without another page event", async () => {
  vi.useFakeTimers()
  const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } })
  const stop = resumeReads(client)
  const read = vi
    .fn()
    .mockRejectedValueOnce(new TypeError("Load failed"))
    .mockResolvedValue("back")
  const observer = new QueryObserver(client, {
    queryKey: ["read"],
    queryFn: read,
  })
  const off = observer.subscribe(() => {})
  try {
    await observer.refetch()
    expect(observer.getCurrentResult().isError).toBe(true)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(observer.getCurrentResult().data).toBe("back")
    expect(read).toHaveBeenCalledTimes(2)
  } finally {
    off()
    stop()
    client.clear()
    vi.useRealTimers()
  }
})
