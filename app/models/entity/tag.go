package entity

// Tag represents a simple tag. ParentID is zero for top-level tags; a non-zero
// value points at another tag of the same tenant and marks this tag as a child
// in the two-level tag hierarchy (e.g. Payment -> Invoice).
type Tag struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Color    string `json:"color"`
	IsPublic bool   `json:"isPublic"`
	ParentID int    `json:"parentId"`
}
