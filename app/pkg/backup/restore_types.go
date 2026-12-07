package backup

// This file declares the data model of a tenant-scoped restore.
//
// A restore only touches the current tenant and is split in two phases:
//  1. Preview parses and validates the uploaded backup.zip without writing
//     anything, and reports every conflict with the target tenant.
//  2. Restore replays the validated content inside a single database
//     transaction. Any failure rolls the whole import back, and retrying the
//     same backup never duplicates data.
//
// Credentials and secrets (api_key, security_stamp, oauth/user providers,
// tenant settings) are never imported from the backup. New users are created
// with empty secrets and have to go through the normal sign-in flow.

import "time"

// Tables that a restore is allowed to read. Everything else that an export
// may contain (oauth_providers, user_providers, notifications, ...) is
// deliberately ignored so that secrets and unrelated data never cross tenants.
var restoreTables = []string{
	"tenants",
	"users",
	"tags",
	"posts",
	"post_tags",
	"attachments",
}

// requiredTables must all be present in the backup, even if their JSON array
// is empty. A missing file means the archive is not a valid Fider backup.
var requiredTables = restoreTables

// Issue severity levels reported by a preview.
const (
	// IssueError blocks the restore: the package is invalid or cannot be
	// applied without overwriting/duplicating existing data.
	IssueError = "error"
	// IssueConflict does not block the restore, the importer reconciles it
	// (e.g. reuse an existing tag or user instead of inserting a new row).
	IssueConflict = "conflict"
)

// Issue describes a single validation finding against the target tenant.
type Issue struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AttachmentSummary describes one attachment referenced by the backup.
type AttachmentSummary struct {
	BlobKey   string `json:"blobKey"`
	PostID    int    `json:"postId"`
	CommentID *int   `json:"commentId,omitempty"`
	// Present is true when the blobs/ entry exists inside the backup archive.
	Present bool `json:"present"`
	// Size of the blob inside the archive, zero when missing.
	Size int64 `json:"size"`
	// ExistsInTarget is true when the target tenant already stores that key.
	ExistsInTarget bool `json:"existsInTarget"`
}

// EntitySummary counts the rows the backup carries for each restorable table.
type EntitySummary struct {
	Users       int `json:"users"`
	Tags        int `json:"tags"`
	Posts       int `json:"posts"`
	PostTags    int `json:"postTags"`
	Attachments int `json:"attachments"`
	Blobs       int `json:"blobs"`
}

// Preview is the result of validating a backup against the current tenant.
// When HasErrors is false the backup can be handed to Restore.
type Preview struct {
	// SourceTenantID / SourceTenantName identify the tenant row embedded in
	// the backup and are used to prove the package is single-tenant.
	SourceTenantID   int    `json:"sourceTenantId"`
	SourceTenantName string `json:"sourceTenantName"`

	Summary     EntitySummary       `json:"summary"`
	Issues      []Issue             `json:"issues"`
	Attachments []AttachmentSummary `json:"attachments"`

	// UserConflicts lists backup users whose email already exists in the
	// target tenant. They are reused, never overwritten.
	UserConflicts []UserConflict `json:"userConflicts"`
	// TagConflicts lists backup tags whose name or slug collides with a tag
	// the target tenant already owns.
	TagConflicts []TagConflict `json:"tagConflicts"`
	// PostConflicts lists backup posts whose number/slug/id already exists.
	PostConflicts []PostConflict `json:"postConflicts"`
}

// UserConflict describes a user matched by email inside the target tenant.
type UserConflict struct {
	BackupUserID int    `json:"backupUserId"`
	TargetUserID int    `json:"targetUserId"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	// Reused is always true: matched accounts are reused as-is, the backup
	// never replaces credentials or profile data.
	Reused bool `json:"reused"`
}

// TagConflict describes a name/slug collision with an existing tag.
type TagConflict struct {
	BackupTagID int    `json:"backupTagId"`
	TargetTagID int    `json:"targetTagId"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	// AttributeMismatch is true when same-name tags have different color or
	// visibility. The target tag wins and the mismatch is surfaced as an error.
	AttributeMismatch bool `json:"attributeMismatch"`
}

// PostConflict describes a collision with an existing post.
type PostConflict struct {
	BackupPostID int    `json:"backupPostId"`
	TargetPostID int    `json:"targetPostId"`
	Number       int    `json:"number"`
	Slug         string `json:"slug"`
	// SameContent is true when the existing row already carries the same
	// title, in which case a retry simply skips the post (idempotency).
	SameContent bool `json:"sameContent"`
}

// HasErrors reports whether the preview found blocking issues.
func (p *Preview) HasErrors() bool {
	for _, issue := range p.Issues {
		if issue.Level == IssueError {
			return true
		}
	}
	return false
}

// RestoreResult is returned after a successful, fully committed restore.
type RestoreResult struct {
	UsersCreated    int `json:"usersCreated"`
	UsersReused     int `json:"usersReused"`
	TagsCreated     int `json:"tagsCreated"`
	TagsReused      int `json:"tagsReused"`
	PostsCreated    int `json:"postsCreated"`
	PostsSkipped    int `json:"postsSkipped"`
	PostTagsCreated int `json:"postTagsCreated"`
	PostTagsSkipped int `json:"postTagsSkipped"`
	// Attachments counts post attachment metadata rows recreated.
	Attachments        int `json:"attachmentsCreated"`
	AttachmentsSkipped int `json:"attachmentsSkipped"`
	BlobsCreated       int `json:"blobsCreated"`
	BlobsSkipped       int `json:"blobsSkipped"`
}

// backupRow is one decoded JSON object from a table export. Values keep the
// loose encoding produced by the exporter (numbers as int64/float64, etc).
type backupRow map[string]any

// parsedBackup holds the decoded archive content plus the raw blob payloads.
type parsedBackup struct {
	tables      map[string][]backupRow
	blobs       map[string][]byte
	blobSizes   map[string]int64
	createdAt   time.Time
	sourceID    int
	sourceName  string
	orderedKeys []string
}

func (b *parsedBackup) table(name string) []backupRow {
	return b.tables[name]
}
