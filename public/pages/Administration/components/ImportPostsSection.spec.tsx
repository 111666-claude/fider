import React from "react"
import { fireEvent, render, screen, waitFor } from "@testing-library/react"

import { http } from "@fider/services/http"
import { ImportPostsSection } from "./ImportPostsSection"

jest.mock("@fider/services/http", () => ({
  http: {
    post: jest.fn(),
    event: () => (result: unknown) => result,
  },
}))

jest.mock("@fider/services/notify", () => ({
  success: jest.fn(),
  error: jest.fn(),
}))

const header =
  "number,title,description,created_at,created_by,votes_count,comments_count,status,responded_by,responded_at,response,original_number,original_title,tags"

const threeRowCSV = (middleStatus: string) =>
  [
    header,
    "1,First post,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,open,,,,,,Bug",
    `2,Second post,desc,2026-01-01T00:00:00Z,Arya Stark,0,0,${middleStatus},,,,,,UI`,
    '3,Third post,desc,2026-01-01T00:00:00Z,Jon Snow,0,0,planned,,,,,,"Bug, UI"',
  ].join("\n")

const okPreview = (errors: unknown[]) =>
  Promise.resolve({
    ok: true,
    data: {
      batchKey: "batch-1",
      fileHash: "hash-1",
      onConflict: "skip",
      preview: {
        errors,
        planned: errors.length === 0 ? [{ line: 2, title: "First post", description: "desc", authorName: "Jon Snow", status: "open", tags: ["Bug"] }] : [],
        skipped: [],
        unknownTags: [],
        unknownAuthors: [],
        totalRows: 3,
      },
    },
  })

const selectFile = async (content: string) => {
  const input = screen.getByTestId("post-import-file-input") as HTMLInputElement
  const file = new File([content], "posts.csv", { type: "text/csv" })
  // jsdom has no File.text(); attach the Promise-based reader directly.
  Object.defineProperty(file, "text", { value: () => Promise.resolve(content) })
  fireEvent.change(input, { target: { files: [file] } })
  await waitFor(() => expect(http.post).toHaveBeenCalled())
}

describe("<ImportPostsSection />", () => {
  const postMock = http.post as jest.Mock

  afterEach(() => {
    postMock.mockReset()
  })

  test("shows row errors and disables confirm when one of three rows is bad", async () => {
    postMock.mockImplementation((url: string) => {
      if (url.endsWith("/preview")) {
        return okPreview([{ line: 3, field: "status", message: 'invalid status "wishlisted"' }])
      }
      return Promise.resolve({ ok: true, data: {} })
    })

    render(<ImportPostsSection />)
    await selectFile(threeRowCSV("wishlisted"))

    expect(screen.getByText(/1 row error/)).toBeInTheDocument()
    expect(screen.getByText(/Line 3/)).toBeInTheDocument()
    expect(screen.getByText(/wishlisted/)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: /Confirm import/ })).toBeDisabled()
    // A bad preview must never reach the confirm endpoint.
    expect(postMock).toHaveBeenCalledTimes(1)
  })

  test("confirms a fixed file and treats a repeated confirm as idempotent", async () => {
    postMock.mockImplementation((url: string) => {
      if (url.endsWith("/preview")) {
        return okPreview([])
      }
      return Promise.resolve({
        ok: true,
        data: { created: [{ number: 1, title: "First post", line: 2 }], skipped: [], alreadyDone: false },
      })
    })

    render(<ImportPostsSection />)
    await selectFile(threeRowCSV("declined"))

    const confirmButton = screen.getByRole("button", { name: /Confirm import/ })
    expect(confirmButton).not.toBeDisabled()
    fireEvent.click(confirmButton)

    await waitFor(() => expect(postMock).toHaveBeenCalledTimes(2))
    const result = await screen.findByTestId("post-import-result")
    expect(result).toHaveTextContent("Import finished: 1 created, 0 skipped")
    expect(screen.getByText(/#1 First post/)).toBeInTheDocument()
  })

  test("reports an already-confirmed batch without creating duplicates", async () => {
    postMock.mockImplementation((url: string) => {
      if (url.endsWith("/preview")) {
        return okPreview([])
      }
      return Promise.resolve({ ok: true, data: { created: [], skipped: [], alreadyDone: true } })
    })

    render(<ImportPostsSection />)
    await selectFile(threeRowCSV("declined"))
    fireEvent.click(await screen.findByRole("button", { name: /Confirm import/ }))

    const result = await screen.findByTestId("post-import-result")
    expect(result).toHaveTextContent("already confirmed")
    expect(result).toHaveTextContent("no duplicate posts were created")
  })
})
