import React from "react"
import { Post, PostStatus, UserRole, UserStatus } from "@fider/models"
import { PointVoteControl } from "@fider/components"
import { FiderContext, Fider, http } from "@fider/services"
import { setupModalRoot } from "@fider/services/testing"
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react"

const post: Post = {
  id: 1,
  number: 10,
  slug: "budget-idea",
  title: "Budget idea",
  description: "",
  createdAt: "",
  status: PostStatus.Open.value,
  user: {
    id: 1,
    name: "Author",
    isTrusted: false,
    role: UserRole.Visitor,
    status: UserStatus.Active,
    avatarURL: "",
  },
  hasVoted: false,
  response: null,
  votesCount: 0,
  commentsCount: 0,
  tags: [],
  isApproved: true,
}

const initialBudget = { budget: 3, used: 0, remaining: 3, allocations: [] }
const updatedBudget = {
  budget: 3,
  used: 1,
  remaining: 2,
  allocations: [{ postId: 1, postNumber: 10, title: "Budget idea", points: 1 }],
}

const budgetFider = () =>
  Fider.initialize({
    settings: { environment: "test", oauth: [] },
    tenant: { id: 1, name: "Demo", subdomain: "demo", locale: "en", votePointsBudget: 3 },
    user: { id: 2, name: "Arya Stark", role: UserRole.Visitor, status: UserStatus.Active },
  })

describe("<PointVoteControl />", () => {
  beforeEach(() => {
    setupModalRoot()
    jest.restoreAllMocks()
  })

  test("loads the budget and allocates a point through the API", async () => {
    const getSpy = jest.spyOn(http, "get").mockResolvedValue({ ok: true, data: initialBudget } as any)
    const putSpy = jest.spyOn(http, "put").mockResolvedValue({ ok: true, data: { budget: updatedBudget } } as any)

    render(
      <FiderContext.Provider value={budgetFider()}>
        <PointVoteControl post={post} variant="panel" />
      </FiderContext.Provider>
    )

    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("/api/v1/user/vote-budget"))
    await waitFor(() => expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "0"))

    await act(async () => {
      fireEvent.click(screen.getByLabelText("Add one point"))
    })

    await waitFor(() => expect(putSpy).toHaveBeenCalledWith("/api/v1/posts/10/votes", { points: 1 }))
    await screen.findByText("You allocated 1 point")
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "1")
  })

  test("unauthenticated visitors see the sign-in prompt", () => {
    const anonFider = Fider.initialize({
      settings: { environment: "test", oauth: [] },
      tenant: { id: 1, votePointsBudget: 3 },
      user: undefined,
    })

    render(
      <FiderContext.Provider value={anonFider}>
        <PointVoteControl post={post} variant="panel" />
      </FiderContext.Provider>
    )

    expect(screen.getByText("Sign in to allocate points")).toBeInTheDocument()
  })
})
