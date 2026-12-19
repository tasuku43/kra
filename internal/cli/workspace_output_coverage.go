package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tasuku43/kra/internal/app/records"
)

type workspaceOutputCoverage string

const (
	workspaceOutputCoverageRecorded      workspaceOutputCoverage = "recorded"
	workspaceOutputCoverageEmpty         workspaceOutputCoverage = "empty"
	workspaceOutputCoverageNotesOnly     workspaceOutputCoverage = "notes-only"
	workspaceOutputCoverageArtifactsOnly workspaceOutputCoverage = "artifacts-only"
	workspaceOutputCoverageDocumented    workspaceOutputCoverage = "documented"
)

type workspaceOutputCoverageSummary struct {
	Coverage       workspaceOutputCoverage
	NotesCount     int
	ArtifactsCount int
	OtherCount     int
}

func deriveWorkspaceOutputCoverage(root string, scope string, workspaceID string) (workspaceOutputCoverageSummary, error) {
	wsPath := filepath.Join(root, "workspaces", workspaceID)
	if scope == "archived" {
		wsPath = filepath.Join(root, "archive", workspaceID)
	}
	return deriveWorkspaceOutputCoverageForPath(wsPath)
}

func deriveWorkspaceOutputCoverageForPath(wsPath string) (workspaceOutputCoverageSummary, error) {
	var result workspaceOutputCoverageSummary
	files, err := records.Files(wsPath)
	if err != nil {
		return result, err
	}
	meta, err := loadWorkspaceMetaFile(wsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	for _, file := range files {
		if file.Bytes == 0 {
			continue
		}
		path := filepath.Join(wsPath, file.Path)
		if hash, ok := meta.TemplateFiles[file.Path]; ok {
			info, err := os.Lstat(path)
			if err != nil {
				return result, err
			}
			got, err := hashWorkspaceFile(path, fs.FileInfoToDirEntry(info))
			if err != nil {
				return result, err
			}
			if got == hash {
				continue
			}
		} else if file.Path == workspaceDocumentFilename && meta.TemplateFiles == nil && file.Bytes == int64(len(defaultWorkspaceDocumentContent)) {
			data, err := os.ReadFile(path)
			if err != nil {
				return result, err
			}
			if string(data) == defaultWorkspaceDocumentContent {
				continue
			}
		}
		switch {
		case strings.HasPrefix(file.Path, "notes/"):
			result.NotesCount++
		case strings.HasPrefix(file.Path, "artifacts/"):
			result.ArtifactsCount++
		default:
			result.OtherCount++
		}
	}
	result.Coverage = classifyWorkspaceOutputCoverage(result.NotesCount, result.ArtifactsCount)
	if result.Coverage == workspaceOutputCoverageEmpty && result.OtherCount > 0 {
		result.Coverage = workspaceOutputCoverageRecorded
	}
	return result, nil
}

func classifyWorkspaceOutputCoverage(notesCount int, artifactsCount int) workspaceOutputCoverage {
	switch {
	case notesCount > 0 && artifactsCount > 0:
		return workspaceOutputCoverageDocumented
	case notesCount > 0:
		return workspaceOutputCoverageNotesOnly
	case artifactsCount > 0:
		return workspaceOutputCoverageArtifactsOnly
	default:
		return workspaceOutputCoverageEmpty
	}
}
