package handlers

import (
	"encoding/base64"
	"fmt"
	"net/http"

	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/pkg/backup"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/pkg/web"
)

// restoreInput carries a base64-encoded backup.zip archive. The web layer
// buffers request bodies as text, so binary uploads travel base64-encoded in
// JSON instead of multipart form data.
type restoreInput struct {
	// Content is the standard base64 (RFC 4648) encoding of backup.zip.
	Content string `json:"content"`
}

// decodeRestoreInput parses and size-checks an uploaded backup payload.
func decodeRestoreInput(c *web.Context) ([]byte, error) {
	if c.Request.ContentLength == 0 {
		return nil, c.BadRequest(web.Map{"error": "request body is empty"})
	}

	var input restoreInput
	if err := c.Bind(&input); err != nil {
		return nil, c.BadRequest(web.Map{"error": "invalid JSON: " + err.Error()})
	}
	if input.Content == "" {
		return nil, c.BadRequest(web.Map{"error": "field 'content' with a base64-encoded backup.zip is required"})
	}

	data, err := base64.StdEncoding.DecodeString(input.Content)
	if err != nil {
		return nil, c.BadRequest(web.Map{"error": "field 'content' is not valid base64: " + err.Error()})
	}
	// The package itself enforces the same limit, but reject obviously huge
	// payloads here too so an oversized upload cannot tie up a request while
	// the restore package allocates and parses it.
	if len(data) > backup.MaxBackupSize {
		return nil, c.BadRequest(web.Map{
			"error": fmt.Sprintf("backup is %d bytes, maximum allowed is %d", len(data), backup.MaxBackupSize),
		})
	}
	return data, nil
}

// PreviewRestoreBackup validates an uploaded backup against the current tenant
// and returns conflicts, attachment summary and errors without writing data.
func PreviewRestoreBackup() web.HandlerFunc {
	return func(c *web.Context) error {
		if !isRestoreAuthorized(c) {
			return c.Forbidden()
		}

		data, err := decodeRestoreInput(c)
		if err != nil {
			return err
		}

		preview, err := backup.PreviewRestore(c, data)
		if err != nil {
			log.Error(c, errors.Wrap(err, "failed to preview backup restore"))
			return c.Failure(err)
		}
		return c.Ok(web.Map{
			"canRestore": !preview.HasErrors(),
			"preview":    preview,
		})
	}
}

// RestoreBackup runs the validated restore inside the request transaction.
// The surrounding middleware rolls everything back when this returns an
// error, so partial imports are impossible.
func RestoreBackup() web.HandlerFunc {
	return func(c *web.Context) error {
		if !isRestoreAuthorized(c) {
			return c.Forbidden()
		}

		data, err := decodeRestoreInput(c)
		if err != nil {
			return err
		}

		preview, result, err := backup.Restore(c, data)
		if err != nil {
			if preview != nil && preview.HasErrors() {
				return c.JSON(http.StatusConflict, web.Map{
					"error":   err.Error(),
					"preview": preview,
				})
			}
			log.Error(c, errors.Wrap(err, "failed to restore backup"))
			return c.Failure(err)
		}
		return c.Ok(web.Map{
			"result":  result,
			"preview": preview,
		})
	}
}

// isRestoreAuthorized is a defense-in-depth check on top of the route-level
// IsAuthorized(RoleAdministrator) middleware: restore is an admin-only,
// tenant-scoped operation.
func isRestoreAuthorized(c *web.Context) bool {
	user := c.User()
	if user == nil || user.Role != enum.RoleAdministrator {
		return false
	}
	return c.Tenant() != nil
}
