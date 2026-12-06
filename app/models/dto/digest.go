package dto

import "time"

// DigestItem is one event rendered in a daily digest email. All fields are
// plain values; the email template applies contextual HTML escaping.
type DigestItem struct {
	Kind       string    `json:"kind"`
	KindLabel  string    `json:"kindLabel"`
	Title      string    `json:"title"`
	ActorName  string    `json:"actorName"`
	EventAt    time.Time `json:"eventAt"`
	PostNumber int       `json:"postNumber"`
	PostSlug   string    `json:"postSlug"`
	URL        string    `json:"url"`
}
