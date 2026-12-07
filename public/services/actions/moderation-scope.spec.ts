import { actions } from "@fider/services"
import { httpMock } from "@fider/services/testing"

describe("moderation scope actions", () => {
  test("getModerationScope calls the per-user scope endpoint", async () => {
    const http = httpMock.alwaysOk()

    await actions.getModerationScope(7)

    expect(http.get).toHaveBeenCalledWith("/api/v1/users/7/moderation-scope")
  })

  test("setModerationScope PUTs the selected tag slugs", async () => {
    const http = httpMock.alwaysOk()

    await actions.setModerationScope(7, ["payment", "logistics"])

    expect(http.put).toHaveBeenCalledWith("/api/v1/users/7/moderation-scope", {
      tagSlugs: ["payment", "logistics"],
    })
  })

  test("setModerationScope sends an empty array to restore tenant-wide access", async () => {
    const http = httpMock.alwaysOk()

    await actions.setModerationScope(7, [])

    expect(http.put).toHaveBeenCalledWith("/api/v1/users/7/moderation-scope", { tagSlugs: [] })
  })
})
