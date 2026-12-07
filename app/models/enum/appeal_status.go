package enum

//AppealStatus is the status of an appeal against a moderation decision
type AppealStatus string

var (
	//AppealPending is an appeal waiting for a second moderator to review it
	AppealPending AppealStatus = "pending"
	//AppealApproved is an appeal whose reviewer restored and published the post
	AppealApproved AppealStatus = "approved"
	//AppealUpheld is an appeal whose reviewer kept the original moderation decision
	AppealUpheld AppealStatus = "upheld"
	//AppealWithdrawn is an appeal cancelled by its author before any ruling
	AppealWithdrawn AppealStatus = "withdrawn"
)
