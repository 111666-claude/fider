-- Optional per-user fixed point budget for voting.
--
-- tenants.vote_points_budget = 0 (the default) keeps the legacy behaviour: each user
-- has one vote per post and post_votes rows are counted (COUNT(*)). A positive value
-- enables point allocation: every user may distribute exactly that many points across
-- posts, and each post_votes.points row holds the amount allocated to that post.
ALTER TABLE tenants ADD COLUMN vote_points_budget INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tenants ADD CONSTRAINT tenants_vote_points_budget_check CHECK (vote_points_budget >= 0);

-- One row per (user, post) allocation. In legacy tenants the column stays at its
-- default of 1, so SUM(points) is equivalent to COUNT(*). In budget tenants it is the
-- number of points the user assigned to the post (rows are deleted when it drops to 0).
ALTER TABLE post_votes ADD COLUMN points INTEGER NOT NULL DEFAULT 1;
ALTER TABLE post_votes ADD CONSTRAINT post_votes_points_check CHECK (points > 0);
