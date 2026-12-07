package backup

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/getfider/fider/app/pkg/errors"
)

// MaxBackupSize caps the size of an uploaded backup archive (25 MiB) and the
// size of any single uncompressed blob inside it. It keeps a malicious archive
// from exhausting memory while staying above realistic tenant exports.
const MaxBackupSize = 25 * 1024 * 1024

// maxBlobSize caps a single uncompressed blob payload.
const maxBlobSize = MaxBackupSize

// readBackup opens the ZIP archive from data and decodes every restorable
// table plus the blobs/ payloads. It performs only format-level validation:
// tenant scoping and referential checks happen in buildPreview.
func readBackup(data []byte) (*parsedBackup, []Issue) {
	var issues []Issue

	if len(data) == 0 {
		return nil, []Issue{errorIssue("empty_backup", "uploaded backup is empty")}
	}
	if len(data) > MaxBackupSize {
		return nil, []Issue{errorIssue("backup_too_large",
			fmt.Sprintf("backup is %d bytes, maximum allowed is %d", len(data), MaxBackupSize))}
	}

	zipReader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, []Issue{errorIssue("invalid_zip", "backup is not a valid zip file: "+err.Error())}
	}

	parsed := &parsedBackup{
		tables:    make(map[string][]backupRow),
		blobs:     make(map[string][]byte),
		blobSizes: make(map[string]int64),
	}

	seenTables := make(map[string]bool)
	for _, file := range zipReader.File {
		// Reject zip slip style entries regardless of the OS we run on.
		cleanName := path.Clean(file.Name)
		if strings.HasPrefix(cleanName, "../") || cleanName == ".." || path.IsAbs(cleanName) {
			issues = append(issues, errorIssue("unsafe_entry",
				fmt.Sprintf("archive entry %q escapes the backup root", file.Name)))
			continue
		}
		if file.FileInfo().IsDir() {
			continue
		}

		switch {
		case strings.HasSuffix(cleanName, ".json"):
			tableName := strings.TrimSuffix(path.Base(cleanName), ".json")
			if !isRestorableTable(tableName) {
				// Credential-bearing and unrelated tables are ignored by
				// design; record nothing about them.
				continue
			}
			if seenTables[tableName] {
				issues = append(issues, errorIssue("duplicate_table",
					fmt.Sprintf("table %q appears more than once in the archive", tableName)))
				continue
			}
			seenTables[tableName] = true

			rows, err := readTableFile(file)
			if err != nil {
				issues = append(issues, errorIssue("invalid_table_json",
					fmt.Sprintf("table %q is not valid JSON: %s", tableName, err.Error())))
				continue
			}
			parsed.tables[tableName] = rows

		case strings.HasPrefix(cleanName, "blobs/"):
			key := strings.TrimPrefix(cleanName, "blobs/")
			if key == "" || strings.Contains(key, "..") {
				issues = append(issues, errorIssue("invalid_blob_key",
					fmt.Sprintf("blob entry %q has an invalid key", file.Name)))
				continue
			}
			if _, exists := parsed.blobs[key]; exists {
				issues = append(issues, errorIssue("duplicate_blob",
					fmt.Sprintf("blob %q appears more than once in the archive", key)))
				continue
			}
			content, err := readLimitedBlob(file)
			if err != nil {
				issues = append(issues, errorIssue("blob_too_large",
					fmt.Sprintf("blob %q exceeds the %d byte limit", key, maxBlobSize)))
				continue
			}
			parsed.blobs[key] = content
			parsed.blobSizes[key] = int64(len(content))
			parsed.orderedKeys = append(parsed.orderedKeys, key)

		default:
			// Unknown entries are tolerated so newer exporters stay readable,
			// but nothing outside tables and blobs is ever restored.
			continue
		}
	}

	for _, tableName := range requiredTables {
		if !seenTables[tableName] {
			issues = append(issues, errorIssue("missing_table",
				fmt.Sprintf("backup is missing required table file %q.json", tableName)))
		}
	}

	if len(issues) > 0 {
		return nil, issues
	}
	return parsed, nil
}

func readTableFile(file *zip.File) ([]backupRow, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()

	// Table JSON is bounded by the overall archive size limit.
	raw, err := io.ReadAll(io.LimitReader(reader, MaxBackupSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxBackupSize {
		return nil, errors.New("table content exceeds the backup size limit")
	}

	rows := make([]backupRow, 0)
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func readLimitedBlob(file *zip.File) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()

	content, err := io.ReadAll(io.LimitReader(reader, maxBlobSize+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxBlobSize {
		return nil, errors.New("blob too large")
	}
	return content, nil
}

func isRestorableTable(name string) bool {
	for _, tableName := range restoreTables {
		if tableName == name {
			return true
		}
	}
	return false
}

func errorIssue(code, message string) Issue {
	return Issue{Level: IssueError, Code: code, Message: message}
}

func conflictIssue(code, message string) Issue {
	return Issue{Level: IssueConflict, Code: code, Message: message}
}
