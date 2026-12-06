package jobs_test

import (
	"testing"

	"github.com/getfider/fider/app/jobs"
	. "github.com/getfider/fider/app/pkg/assert"
)

func TestDailyDigestJob_Schedule_IsCorrect(t *testing.T) {
	RegisterT(t)

	job := &jobs.DailyDigestJobHandler{}
	// Every 15 minutes at second 0 (6-field cron with seconds).
	Expect(job.Schedule()).Equals("0 */15 * * * *")
}
