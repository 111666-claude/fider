package postgres_test

import (
	"testing"

	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/query"
	. "github.com/getfider/fider/app/pkg/assert"
	"github.com/getfider/fider/app/pkg/bus"
)

func TestPostImportBatch_SaveGetAndConfirm(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	batch := &entity.PostImportBatch{
		BatchKey:  "batch-save-get",
		FileHash:  "abc123",
		Status:    entity.PostImportBatchStatusPending,
		TotalRows: 3,
	}
	err := bus.Dispatch(jonSnowCtx, &cmd.SavePostImportBatch{Batch: batch})
	Expect(err).IsNil()
	Expect(batch.ID).NotEquals(0)
	Expect(batch.CreatedBy).Equals(jonSnow.ID)

	getBatch := &query.GetPostImportBatch{BatchKey: "batch-save-get"}
	err = bus.Dispatch(jonSnowCtx, getBatch)
	Expect(err).IsNil()
	Expect(getBatch.Result.FileHash).Equals("abc123")
	Expect(getBatch.Result.Status).Equals(entity.PostImportBatchStatusPending)
	Expect(getBatch.Result.TenantID).Equals(demoTenant.ID)

	// First confirm flips the pending batch.
	mark := &cmd.MarkPostImportBatchConfirmed{Batch: getBatch.Result}
	err = bus.Dispatch(jonSnowCtx, mark)
	Expect(err).IsNil()
	Expect(mark.Result).IsTrue()

	// A second confirm must not match any pending row, keeping retries safe.
	markAgain := &cmd.MarkPostImportBatchConfirmed{Batch: getBatch.Result}
	err = bus.Dispatch(jonSnowCtx, markAgain)
	Expect(err).IsNil()
	Expect(markAgain.Result).IsFalse()

	// The stored row is now confirmed.
	err = bus.Dispatch(jonSnowCtx, getBatch)
	Expect(err).IsNil()
	Expect(getBatch.Result.Status).Equals(entity.PostImportBatchStatusConfirmed)
	Expect(getBatch.Result.ConfirmedAt).IsNotNil()
}

func TestPostImportBatch_TenantIsolation(t *testing.T) {
	SetupDatabaseTest(t)
	defer TeardownDatabaseTest()

	batch := &entity.PostImportBatch{
		BatchKey:  "shared-key",
		FileHash:  "h1",
		Status:    entity.PostImportBatchStatusPending,
		TotalRows: 1,
	}
	Expect(bus.Dispatch(jonSnowCtx, &cmd.SavePostImportBatch{Batch: batch})).IsNil()

	// The same key on another tenant must not resolve the demo tenant's batch.
	err := bus.Dispatch(avengersTenantCtx, &query.GetPostImportBatch{BatchKey: "shared-key"})
	Expect(err).IsNotNil()
}
