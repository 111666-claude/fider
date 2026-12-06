package enum

import (
	"time"
	_ "time/tzdata" // embed the IANA database so LoadLocation works on minimal images
)

// Digest setting keys stored in user_settings.
const (
	// DigestSettingEnabled is "1" when the user wants one daily digest email
	// instead of the per-event email notifications.
	DigestSettingEnabled = "digest_enabled"
	// DigestSettingTimezone is the IANA timezone used to compute the fixed
	// daily collection window, e.g. "America/New_York".
	DigestSettingTimezone = "digest_timezone"
	// DigestDefaultTimezone is used when no timezone is configured.
	DigestDefaultTimezone = "UTC"
)

// DigestEventKind identifies the kind of post event collected in a digest.
type DigestEventKind string

var (
	// DigestEventNewPost is a newly created (and approved) post.
	DigestEventNewPost DigestEventKind = "new_post"
	// DigestEventNewComment is a new comment or reply on a post.
	DigestEventNewComment DigestEventKind = "new_comment"
	// DigestEventMention is an @mention or reply that targets the user.
	DigestEventMention DigestEventKind = "mention"
	// DigestEventStatusChanged is a post status change.
	DigestEventStatusChanged DigestEventKind = "status_changed"
)

// ValidDigestTimezone reports whether name is a loadable IANA timezone.
func ValidDigestTimezone(name string) bool {
	if name == "" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}
