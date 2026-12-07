package entity

import (
	"encoding/json"

	"github.com/getfider/fider/app/models/enum"
)

// User represents an user inside our application
type User struct {
	ID            int             `json:"id"`
	Name          string          `json:"name"`
	Tenant        *Tenant         `json:"-"`
	Email         string          `json:"-"`
	Role          enum.Role       `json:"role"`
	Providers     []*UserProvider `json:"-"`
	AvatarBlobKey string          `json:"-"`
	AvatarType    enum.AvatarType `json:"-"`
	AvatarURL     string          `json:"avatarURL,omitempty"`
	Status        enum.UserStatus `json:"status"`
	IsTrusted     bool            `json:"isTrusted"`
	SecurityStamp string          `json:"-"`

	// ModerationTagIDs holds the tag scope of a collaborator (moderator).
	// A non-nil slice restricts moderation to posts (and their comments)
	// carrying at least one of these tags. Nil means the scope was never
	// loaded: such collaborators keep tenant-wide access (the historical
	// behaviour). An empty slice is an explicitly empty scope (no access).
	// Only meaningful for RoleCollaborator: administrators are never scoped,
	// visitors never moderate. Loaded per-request by the middleware.
	ModerationTagIDs []int `json:"-"`

	// ModerationTagSlugs mirrors ModerationTagIDs as tag slugs, so scope checks
	// against Post.Tags (which are slugs) need no extra database round-trip.
	ModerationTagSlugs []string `json:"-"`
}

// HasProvider returns true if current user has registered with given provider
func (u *User) HasProvider(provider string) bool {
	for _, p := range u.Providers {
		if p.Name == provider {
			return true
		}
	}
	return false
}

// IsCollaborator returns true if user has special permissions
func (u *User) IsCollaborator() bool {
	return u.Role == enum.RoleCollaborator || u.Role == enum.RoleAdministrator
}

// IsAdministrator returns true if user is administrator
func (u *User) IsAdministrator() bool {
	return u.Role == enum.RoleAdministrator
}

// HasModerationScope reports whether a tag scope was loaded for this user.
// A collaborator without any scope row remains an unscoped, tenant-wide moderator.
func (u *User) HasModerationScope() bool {
	return u.ModerationTagIDs != nil
}

// CanModeratePost reports whether the user may moderate (list, review, edit or
// receive staff notifications for) the given post under their tag scope.
//
// Administrators and unscoped collaborators keep full tenant access. A scoped
// collaborator only reaches posts that currently carry at least one in-scope
// tag, so permission changes the instant a post's tags change: the post's live
// tag slugs are evaluated on every call rather than cached.
func (u *User) CanModeratePost(post *Post) bool {
	if u == nil || post == nil || !u.IsCollaborator() {
		return false
	}
	if u.IsAdministrator() || !u.HasModerationScope() {
		return true
	}
	if len(u.ModerationTagSlugs) == 0 || len(post.Tags) == 0 {
		return false
	}
	for _, tagSlug := range post.Tags {
		for _, scopeSlug := range u.ModerationTagSlugs {
			if tagSlug == scopeSlug {
				return true
			}
		}
	}
	return false
}

// CanModerateTagSlug reports whether assigning or removing the given tag is
// within the user's scope. Administrators and unscoped collaborators may handle
// any tag; a scoped collaborator may only touch tags inside their own scope.
func (u *User) CanModerateTagSlug(tagSlug string) bool {
	if u == nil || !u.IsCollaborator() {
		return false
	}
	if u.IsAdministrator() || !u.HasModerationScope() {
		return true
	}
	for _, scopeSlug := range u.ModerationTagSlugs {
		if tagSlug == scopeSlug {
			return true
		}
	}
	return false
}

// RequiresModeration returns true if user requires moderation
func (u *User) RequiresModeration() bool {
	return u.Role == enum.RoleVisitor && !u.IsTrusted
}

// UserProvider represents the relationship between an User and an Authentication provide
type UserProvider struct {
	Name string
	UID  string
}

// UserWithEmail is a wrapper around User that includes the email field when marshaling to JSON
type UserWithEmail struct {
	*User
}

func (umc UserWithEmail) MarshalJSON() ([]byte, error) {
	type Alias User // Prevent recursion
	return json.Marshal(&struct {
		*Alias
		Email string `json:"email"`
	}{
		Alias: (*Alias)(umc.User),
		Email: umc.Email,
	})
}
