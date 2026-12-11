package main

import (
	"errors"
	"path/filepath"

	plugin "github.com/CodeClarityCE/plugin-codeql/src"
	codeclarity "github.com/CodeClarityCE/utility-types/codeclarity_db"
	"github.com/google/uuid"
)

// The reasons shown when the step cannot start.
const (
	missingSettingsReason = "the CodeQL settings are missing"
	languageReason        = "CodeQL cannot analyze this language, choose one of: "
	noOwnerReason         = "the analysis is not linked to an organization and a project, start a new analysis"
	foreignSourceReason   = "an analysis can only read its own project's source, start a new analysis"
	missingSourceReason   = "the project source could not be found"
)

// stepInput reads the source folder and language of a CodeQL step; its error is the reason to show.
func stepInput(basePath, name string, analysis codeclarity.Analysis) (folder string, target plugin.Target, err error) {
	settings, ok := analysis.Config[name].(map[string]any)
	if !ok {
		return "", target, errors.New(missingSettingsReason)
	}
	source, ok := settings["project"].(string)
	if !ok {
		return "", target, errors.New(missingSourceReason)
	}
	language, _ := settings["language"].(string)
	if target, ok = plugin.FindTarget(language); !ok {
		return "", target, errors.New(languageReason + plugin.AllowedLanguages())
	}
	folder, err = ownSourceFolder(basePath, source, analysis)
	return folder, target, err
}

// ownSourceFolder resolves a folder under basePath, refusing any outside the project of the analysis row.
func ownSourceFolder(basePath, folder string, analysis codeclarity.Analysis) (string, error) {
	if analysis.OrganizationId == uuid.Nil || analysis.ProjectId == nil || *analysis.ProjectId == uuid.Nil {
		return "", errors.New(noOwnerReason)
	}
	own := filepath.Join(analysis.OrganizationId.String(), "projects", analysis.ProjectId.String())
	if !isBelow(own, folder) {
		return "", errors.New(foreignSourceReason)
	}

	// A link that leaves the project is reported like a missing folder.
	root, err := filepath.EvalSymlinks(filepath.Join(basePath, own))
	if err != nil {
		return "", errors.New(missingSourceReason)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(basePath, folder))
	if err != nil || !isBelow(root, resolved) {
		return "", errors.New(missingSourceReason)
	}
	return resolved, nil
}

// isBelow reports whether path is inside root, comparing whole path components.
// The root itself is refused because CodeQL writes next to the source folder.
func isBelow(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}
