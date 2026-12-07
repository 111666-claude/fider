package entity_test

import (
	"encoding/json"
	"testing"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	. "github.com/getfider/fider/app/pkg/assert"
)

func TestUserWithEmail_MarshalJSON(t *testing.T) {

	RegisterT(t)
	user := entity.UserWithEmail{
		User: &entity.User{
			ID:     1,
			Name:   "John Doe",
			Email:  "johndoe@example.com",
			Role:   1,
			Status: 1,
		},
	}

	expectedJSON := `{"id":1,"name":"John Doe","role":"visitor","status":"active","isTrusted":false,"email":"johndoe@example.com"}`

	jsonData, err := json.Marshal(user)
	if err != nil {
		t.Errorf("Failed to marshal user to JSON: %v", err)
	}

	Expect(string(jsonData)).Equals(expectedJSON)

}

func TestUser_MarshalJSON(t *testing.T) {

	RegisterT(t)
	user := entity.User{
		ID:     1,
		Name:   "John Doe",
		Email:  "johndoe@example.com",
		Role:   1,
		Status: 1,
	}

	expectedJSON := `{"id":1,"name":"John Doe","role":"visitor","status":"active","isTrusted":false}`

	jsonData, err := json.Marshal(user)
	if err != nil {
		t.Errorf("Failed to marshal user to JSON: %v", err)
	}

	Expect(string(jsonData)).Equals(expectedJSON)

}

func TestUser_CanModeratePost(t *testing.T) {
	RegisterT(t)

	administrator := &entity.User{Role: enum.RoleAdministrator}
	unscopedCollab := &entity.User{Role: enum.RoleCollaborator} // ModerationTagIDs == nil
	scopedCollab := &entity.User{
		Role:               enum.RoleCollaborator,
		ModerationTagIDs:   []int{1},
		ModerationTagSlugs: []string{"payment"},
	}
	visitor := &entity.User{Role: enum.RoleVisitor}

	paymentPost := &entity.Post{Tags: []string{"payment"}}
	logisticsPost := &entity.Post{Tags: []string{"logistics"}}
	untaggedPost := &entity.Post{Tags: []string{}}
	mixedPost := &entity.Post{Tags: []string{"logistics", "payment"}}

	// Administrators and unscoped collaborators moderate everything.
	for _, u := range []*entity.User{administrator, unscopedCollab} {
		Expect(u.CanModeratePost(paymentPost)).IsTrue()
		Expect(u.CanModeratePost(logisticsPost)).IsTrue()
		Expect(u.CanModeratePost(untaggedPost)).IsTrue()
	}
	Expect(unscopedCollab.HasModerationScope()).IsFalse()

	// A scoped collaborator is bounded by the post's live tags.
	Expect(scopedCollab.HasModerationScope()).IsTrue()
	Expect(scopedCollab.CanModeratePost(paymentPost)).IsTrue()
	Expect(scopedCollab.CanModeratePost(mixedPost)).IsTrue()
	Expect(scopedCollab.CanModeratePost(logisticsPost)).IsFalse()
	Expect(scopedCollab.CanModeratePost(untaggedPost)).IsFalse()

	// Permission tracks tag changes: removing the in-scope tag revokes access.
	paymentPost.Tags = []string{"logistics"}
	Expect(scopedCollab.CanModeratePost(paymentPost)).IsFalse()
	paymentPost.Tags = []string{"payment"}
	Expect(scopedCollab.CanModeratePost(paymentPost)).IsTrue()

	// Visitors and nil inputs never moderate.
	Expect(visitor.CanModeratePost(paymentPost)).IsFalse()
	Expect(scopedCollab.CanModeratePost(nil)).IsFalse()
}

func TestUser_CanModerateTagSlug(t *testing.T) {
	RegisterT(t)

	scopedCollab := &entity.User{
		Role:               enum.RoleCollaborator,
		ModerationTagIDs:   []int{1},
		ModerationTagSlugs: []string{"payment"},
	}
	unscopedCollab := &entity.User{Role: enum.RoleCollaborator}
	administrator := &entity.User{Role: enum.RoleAdministrator}

	Expect(scopedCollab.CanModerateTagSlug("payment")).IsTrue()
	Expect(scopedCollab.CanModerateTagSlug("logistics")).IsFalse()
	Expect(unscopedCollab.CanModerateTagSlug("anything")).IsTrue()
	Expect(administrator.CanModerateTagSlug("anything")).IsTrue()
}
