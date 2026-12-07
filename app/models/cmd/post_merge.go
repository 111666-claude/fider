package cmd

import "github.com/getfider/fider/app/models/entity"

// MergePosts consolidates a source (old/duplicate) post into a target (main)
// post. The store runs the whole operation inside the request transaction:
//   - source votes are copied to the target with per-user deduplication and
//     the source vote rows are removed (a user counts exactly once on the main post);
//   - source comments are moved to the target while keeping their author and
//     created-at timestamp, and their original post is recorded for traceability;
//   - the source is marked as duplicate of the target and a merge ledger row is
//     inserted, which rejects repeated merges and, together with the original_id
//     chain, reverse cycles.
//
// If any check fails or any statement errors, the transaction is rolled back and
// both posts keep their original state.
type MergePosts struct {
	// Source is the post being merged away (the old/duplicate post).
	Source *entity.Post
	// Target is the main post that receives the merged votes and comments.
	Target *entity.Post

	// SourceVotesRemoved is the number of vote rows deleted from the source.
	SourceVotesRemoved int64
	// TargetVotesAdded is the number of distinct source voters newly inserted
	// on the target (overlapping voters are skipped by the unique constraint).
	TargetVotesAdded int64
	// CommentsMoved is the number of comments moved from source to target.
	CommentsMoved int64
}
