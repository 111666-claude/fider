package apiv1

import (
	"net/http"

	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/web"
)

// versionConflictCode is the stable machine-readable code returned for a
// failed optimistic-concurrency check.
const versionConflictCode = "version_conflict"

// respondVersionConflict checks whether err is a post version conflict and,
// if so, writes an HTTP 409 response with the current revision, the latest
// post state and retry hints. It returns handled=true when the error was a
// conflict; the caller must then return respErr to the framework.
func respondVersionConflict(c *web.Context, err error) (handled bool, respErr error) {
	conflict, ok := errors.Cause(err).(*entity.VersionConflictError)
	if !ok || conflict == nil {
		return false, nil
	}

	currentVersion := conflict.CurrentVersion
	if conflict.Current != nil {
		currentVersion = conflict.Current.Version
	}

	respErr = c.JSON(http.StatusConflict, web.Map{
		"code":            versionConflictCode,
		"error":           versionConflictCode,
		"message":         "This feedback was modified by someone else after it was opened. Refresh to load the latest version, review the changes and retry.",
		"retryable":       true,
		"expectedVersion": conflict.ExpectedVersion,
		"currentVersion":  currentVersion,
		"version":         currentVersion,
		"post":            conflict.Current,
		"currentPost":     conflict.Current,
	})
	return true, respErr
}
