import { confirmPostsImport, previewPostsImport } from "./postImport"

const csvContent = "number,title\n1,Hello"

const jsonResponse = (body: unknown, status = 200) => ({
  status,
  json: async () => body,
})

describe("postImport actions", () => {
  const originalFetch = global.fetch

  beforeEach(() => {
    global.fetch = jest.fn()
  })

  afterEach(() => {
    global.fetch = originalFetch
    jest.clearAllMocks()
  })

  test("previewPostsImport posts to the admin preview endpoint", async () => {
    ;(global.fetch as jest.Mock).mockResolvedValue(
      jsonResponse({
        batchKey: "key-1",
        fileHash: "hash-1",
        onConflict: "skip",
        preview: {
          errors: [],
          planned: [],
          skipped: [],
          unknownTags: [],
          unknownAuthors: [],
          totalRows: 0,
        },
      })
    )

    const result = await previewPostsImport({ content: csvContent, onConflict: "skip" })

    expect(result.ok).toBe(true)
    expect(result.data.batchKey).toBe("key-1")
    expect(global.fetch).toHaveBeenCalledWith(
      "/_api/admin/import/posts/preview",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ content: csvContent, onConflict: "skip" }),
      })
    )
  })

  test("confirmPostsImport sends the batch key and keeps the same file content", async () => {
    ;(global.fetch as jest.Mock).mockResolvedValue(
      jsonResponse({
        created: [{ number: 1, title: "Hello", line: 2 }],
        skipped: [],
        alreadyDone: false,
      })
    )

    const result = await confirmPostsImport({ content: csvContent, onConflict: "skip", batchKey: "key-1" })

    expect(result.ok).toBe(true)
    expect(result.data.created).toHaveLength(1)
    expect(result.data.alreadyDone).toBe(false)
    expect(global.fetch).toHaveBeenCalledWith(
      "/_api/admin/import/posts/confirm",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ content: csvContent, onConflict: "skip", batchKey: "key-1" }),
      })
    )
  })

  test("surfaces an error result when the server rejects the file", async () => {
    ;(global.fetch as jest.Mock).mockResolvedValue(jsonResponse({ error: "file content does not match the previewed file" }, 400))

    const result = await confirmPostsImport({ content: csvContent, onConflict: "skip", batchKey: "key-1" })

    expect(result.ok).toBe(false)
  })
})
