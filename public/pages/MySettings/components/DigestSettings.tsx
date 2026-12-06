import React from "react"

import { UserSettings } from "@fider/models"
import { Field, Select, Toggle } from "@fider/components"
import { HStack, VStack } from "@fider/components/layout"
import { i18n } from "@lingui/core"
import { Trans } from "@lingui/react/macro"

interface DigestSettingsProps {
  userSettings: UserSettings
  settingsChanged: (settings: UserSettings) => void
}

const DigestEnabledKey = "digest_enabled"
const DigestTimezoneKey = "digest_timezone"
const DefaultTimezone = "UTC"

// Curated IANA timezones offered in the settings UI. The value is the exact
// IANA name validated by the server (time.LoadLocation).
const TIMEZONE_OPTIONS = [
  "UTC",
  "Pacific/Honolulu",
  "America/Anchorage",
  "America/Los_Angeles",
  "America/Denver",
  "America/Chicago",
  "America/New_York",
  "America/Toronto",
  "America/Sao_Paulo",
  "Atlantic/Reykjavik",
  "Europe/London",
  "Europe/Dublin",
  "Europe/Lisbon",
  "Europe/Paris",
  "Europe/Amsterdam",
  "Europe/Berlin",
  "Europe/Madrid",
  "Europe/Rome",
  "Europe/Stockholm",
  "Europe/Warsaw",
  "Europe/Athens",
  "Europe/Istanbul",
  "Europe/Moscow",
  "Africa/Cairo",
  "Africa/Lagos",
  "Africa/Nairobi",
  "Africa/Johannesburg",
  "Asia/Dubai",
  "Asia/Karachi",
  "Asia/Kolkata",
  "Asia/Kathmandu",
  "Asia/Dhaka",
  "Asia/Bangkok",
  "Asia/Jakarta",
  "Asia/Singapore",
  "Asia/Shanghai",
  "Asia/Hong_Kong",
  "Asia/Taipei",
  "Asia/Manila",
  "Asia/Tokyo",
  "Asia/Seoul",
  "Australia/Perth",
  "Australia/Adelaide",
  "Australia/Brisbane",
  "Australia/Sydney",
  "Australia/Melbourne",
  "Pacific/Auckland",
  "Pacific/Fiji",
].map((value) => ({ value, label: value.replace(/_/g, " ") }))

export const DigestSettings: React.FC<DigestSettingsProps> = (props) => {
  const enabled = props.userSettings[DigestEnabledKey] === "1"
  const timezone = props.userSettings[DigestTimezoneKey] || DefaultTimezone

  const update = (key: string, value: string) => {
    props.settingsChanged({ ...props.userSettings, [key]: value })
  }

  return (
    <Field label={i18n._({ id: "label.digest", message: "Daily email digest" })} className="mt-6">
      <p className="text-muted mb-6">
        <Trans id="mysettings.digest.title">
          Get one daily email with the feedback events from your fixed timezone window. Real-time in-app notifications stay unchanged.
        </Trans>
      </p>

      <VStack spacing={4} className="rounded">
        <HStack spacing={6} justify="between">
          <span>
            <Trans id="mysettings.digest.enabled">Send one summary email each day</Trans>
          </span>
          <Toggle
            active={enabled}
            ariaLabel={i18n._({ id: "mysettings.digest.toggle", message: "Enable daily email digest" })}
            onToggle={(active) => update(DigestEnabledKey, active ? "1" : "0")}
          />
        </HStack>

        {enabled && (
          <Select
            field="digest_timezone"
            label={i18n._({ id: "mysettings.digest.timezone", message: "Timezone for the daily window" })}
            defaultValue={TIMEZONE_OPTIONS.some((o) => o.value === timezone) ? timezone : DefaultTimezone}
            options={TIMEZONE_OPTIONS}
            onChange={(option) => {
              if (option) {
                update(DigestTimezoneKey, option.value)
              }
            }}
          >
            <p className="text-muted mt-1">
              <Trans id="mysettings.digest.timezone.help">
                The window runs from midnight to midnight in this timezone. Events that cross midnight are grouped into the correct local day, and only posts
                you can still view are included.
              </Trans>
            </p>
          </Select>
        )}
      </VStack>
    </Field>
  )
}
