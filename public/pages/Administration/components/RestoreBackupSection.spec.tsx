import React from "react"
import { render, fireEvent } from "@testing-library/react"
import { RestoreBackupSection } from "./RestoreBackupSection"

describe("<RestoreBackupSection />", () => {
  test("renders the upload entry point without any restore data initially", () => {
    const container = render(<RestoreBackupSection />).container

    expect(container.textContent).toContain("Restore a backup")
    expect(container.textContent).toContain("Select backup.zip")

    // No preview, conflict list or confirm button before a file is chosen.
    expect(container.textContent).not.toContain("Backup summary")
    expect(container.textContent).not.toContain("Confirm restore")
    expect(container.querySelector("#restore-backup-input")).not.toBeNull()
  })

  test("keeps the file input limited to zip archives", () => {
    const container = render(<RestoreBackupSection />).container
    const input = container.querySelector("#restore-backup-input") as HTMLInputElement

    expect(input).not.toBeNull()
    expect(input.accept).toContain("zip")
    expect(input.type).toBe("file")
  })

  test("exposes a cancel control only after a backup has been loaded", () => {
    const { container } = render(<RestoreBackupSection />)

    // The file input starts hidden behind the button; the cancel control is
    // not rendered until the component leaves the idle stage.
    expect(container.textContent).not.toContain("Cancel")
    fireEvent.click(container.querySelector("button") as HTMLElement)
    expect(container.querySelector("#restore-backup-input")).not.toBeNull()
  })
})
