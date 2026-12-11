package codeclarity

import (
	"maps"
	"slices"
	"strings"
)

// Target is a language CodeQL may analyze and the build mode it runs with.
type Target struct {
	language  string
	buildMode string
}

// Only languages CodeQL reads from source alone are listed, each with its build mode.
var (
	javascript = Target{language: "javascript-typescript", buildMode: "none"}
	ruby       = Target{language: "ruby", buildMode: "none"}

	targets = map[string]Target{
		"js":                    javascript,
		"ts":                    javascript,
		"javascript":            javascript,
		"typescript":            javascript,
		"javascript-typescript": javascript,
		"ruby":                  ruby,
	}
)

// FindTarget returns the target for a language name, or false when it is not allowed.
func FindTarget(name string) (Target, bool) {
	target, ok := targets[name]
	return target, ok
}

// AllowedLanguages lists the CodeQL languages that may be analyzed.
func AllowedLanguages() string {
	names := map[string]bool{}
	for _, target := range targets {
		names[target.language] = true
	}
	return strings.Join(slices.Sorted(maps.Keys(names)), ", ")
}

// createArgs are the CodeQL arguments that make a database from source.
func (t Target) createArgs(source, database string) []string {
	return []string{
		"database", "create",
		"--language=" + t.language,
		"--build-mode=" + t.buildMode,
		"--source-root=" + source,
		"--", database,
	}
}
