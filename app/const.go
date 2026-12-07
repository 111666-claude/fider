package app

import "errors"

// ErrNotFound represents an object not found error
var ErrNotFound = errors.New("object not found")

// Merge-related rejection sentinels. The merge store returns them (possibly
// wrapped) so handlers can translate them into client-facing 4xx responses.
var (
	// ErrMergeSelf is returned when a post is merged into itself.
	ErrMergeSelf = errors.New("a post cannot be merged into itself")
	// ErrPostAlreadyMerged is returned when the source post already has a merge record.
	ErrPostAlreadyMerged = errors.New("this post has already been merged into another post")
	// ErrMergeCycle is returned when the merge would create a cycle in the
	// post -> main-post chain (e.g. merging the main post back into its duplicate).
	ErrMergeCycle = errors.New("merging these posts would create a circular merge")
	// ErrPostNotMergeable is returned when either post is deleted or otherwise
	// cannot participate in a merge.
	ErrPostNotMergeable = errors.New("this post cannot be merged")
)

// InvitePlaceholder represents the placeholder used by members to invite other users
var InvitePlaceholder = "%invite%"

// ErrUserIDRequired is used when OAuth integration returns an empty user ID
var ErrUserIDRequired = errors.New("UserID is required during OAuth integration")

type key string

func createKey(name string) key {
	return key("FIDER_CTX_" + name)
}

const (
	//FacebookProvider is const for 'facebook'
	FacebookProvider = "facebook"
	//GoogleProvider is const for 'google'
	GoogleProvider = "google"
	//GitHubProvider is const for 'github'
	GitHubProvider = "github"
)

var (
	RequestCtxKey     = createKey("REQUEST")
	TransactionCtxKey = createKey("TRANSACTION")
	TenantCtxKey      = createKey("TENANT")
	LocaleCtxKey      = createKey("LOCALE")
	UserCtxKey        = createKey("USER")
	APIKeyCtxKey      = createKey("API_KEY")
	LogPropsCtxKey    = createKey("LOG_PROPS")
)
