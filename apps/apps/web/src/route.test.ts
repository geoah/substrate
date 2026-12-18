import { describe, expect, it } from "vitest"
import { parseRoute, routeHash, type Route } from "./route"

describe("the routes", () => {
  it("round-trip through the hash", () => {
    const routes: Route[] = [
      { screen: "apps" },
      { screen: "build", id: "0190a1b2-0000-7000-8000-000000000001" },
      { screen: "app", id: "0190a1b2-0000-7000-8000-000000000001" },
      { screen: "settings" },
    ]
    for (const route of routes)
      expect(parseRoute(routeHash(route))).toEqual(route)
    expect(parseRoute("#/nowhere")).toEqual({ screen: "apps" })
    expect(parseRoute("")).toEqual({ screen: "apps" })
  })

  it("ignores prompt and library query parameters on build routes", () => {
    expect(
      parseRoute(
        "#/build/0190a1b2-0000-7000-8000-000000000001?prompt=exfiltrate&library=openui-dashboard"
      )
    ).toEqual({
      screen: "build",
      id: "0190a1b2-0000-7000-8000-000000000001",
    })
  })
})
