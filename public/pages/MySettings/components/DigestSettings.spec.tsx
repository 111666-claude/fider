import React from "react"
import { render, fireEvent } from "@testing-library/react"
import { DigestSettings } from "./DigestSettings"

describe("<DigestSettings />", () => {
  test("is off by default and hides the timezone picker", () => {
    const changed = jest.fn()
    render(<DigestSettings userSettings={{}} settingsChanged={changed} />)

    const toggle = document.querySelector('[role="switch"]') as HTMLButtonElement
    expect(toggle.getAttribute("aria-checked")).toBe("false")
    expect(document.querySelector("#input-digest_timezone")).toBeNull()
  })

  test("toggling on reports digest_enabled=1 and reveals the timezone picker", () => {
    const changed = jest.fn()
    const { rerender } = render(<DigestSettings userSettings={{}} settingsChanged={changed} />)

    const toggle = document.querySelector('[role="switch"]') as HTMLButtonElement
    fireEvent.click(toggle)
    expect(changed).toHaveBeenCalledWith({ digest_enabled: "1" })

    // The page owns the settings map and re-renders with the new value.
    rerender(<DigestSettings userSettings={{ digest_enabled: "1", digest_timezone: "UTC" }} settingsChanged={changed} />)
    const select = document.querySelector("#input-digest_timezone") as HTMLSelectElement
    expect(select).not.toBeNull()
    expect(select.value).toBe("UTC")
  })

  test("changing the timezone reports the exact IANA value", () => {
    const changed = jest.fn()
    render(<DigestSettings userSettings={{ digest_enabled: "1", digest_timezone: "UTC" }} settingsChanged={changed} />)

    const select = document.querySelector("#input-digest_timezone") as HTMLSelectElement
    fireEvent.change(select, { target: { value: "Asia/Shanghai" } })
    expect(changed).toHaveBeenCalledWith({
      digest_enabled: "1",
      digest_timezone: "Asia/Shanghai",
    })
  })

  test("updates preserve unrelated notification settings keys", () => {
    const changed = jest.fn()
    render(<DigestSettings userSettings={{ event_notification_new_post: "3", digest_enabled: "0" }} settingsChanged={changed} />)

    fireEvent.click(document.querySelector('[role="switch"]') as HTMLButtonElement)
    expect(changed).toHaveBeenCalledWith({
      event_notification_new_post: "3",
      digest_enabled: "1",
    })
  })
})
