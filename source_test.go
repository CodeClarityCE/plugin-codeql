package main

import (
	"os"
	"path/filepath"
	"testing"

	plugin "github.com/CodeClarityCE/plugin-codeql/src"
	types_amqp "github.com/CodeClarityCE/utility-types/amqp"
	codeclarity "github.com/CodeClarityCE/utility-types/codeclarity_db"
	plugin_db "github.com/CodeClarityCE/utility-types/plugin_db"
	"github.com/google/uuid"
)

const (
	organization = "11111111-1111-4111-8111-111111111111"
	project      = "22222222-2222-4222-8222-222222222222"
	other        = "33333333-3333-4333-8333-333333333333"
	own          = organization + "/projects/" + project
)

func ownedAnalysis(config any) codeclarity.Analysis {
	projectID := uuid.MustParse(project)
	return codeclarity.Analysis{
		OrganizationId: uuid.MustParse(organization),
		ProjectId:      &projectID,
		Config:         map[string]any{"codeql": config},
	}
}

func mkdir(t *testing.T, base, folder string) string {
	t.Helper()
	path := filepath.Join(base, folder)
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	return path
}

// refusal runs the step, which must fail with a reason before it needs the database.
func refusal(t *testing.T, base string, analysis codeclarity.Analysis) string {
	t.Helper()
	t.Setenv("DOWNLOAD_PATH", base)
	result, status, err := startAnalysis(nil, types_amqp.DispatcherPluginMessage{}, plugin_db.Plugin{Name: "codeql"}, analysis)
	if err != nil || status != codeclarity.FAILURE {
		t.Fatalf("status = %q, err = %v, want a failure", status, err)
	}
	reason, _ := result[codeclarity.StepFailureReasonKey].(string)
	if reason == "" {
		t.Fatal("the failure has no reason")
	}
	return reason
}

func TestOwnFolderIsAccepted(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ruby, _ := plugin.FindTarget("ruby")
	for _, source := range []string{own + "/main", own + "/feature/login", own + "/0123abcd"} {
		want := mkdir(t, base, source)
		config := map[string]any{"project": source, "language": "ruby"}
		folder, target, err := stepInput(base, "codeql", ownedAnalysis(config))
		if err != nil || folder != want || target != ruby {
			t.Errorf("%s: got %q, %v, %v", source, folder, target, err)
		}
	}
}

func TestAnotherFolderIsRefused(t *testing.T) {
	cases := map[string]string{
		"another organization":        other + "/projects/" + project + "/main",
		"another project":             organization + "/projects/" + other + "/main",
		"sibling project prefix":      own + "-2/main",
		"sibling organization prefix": organization + "-2/projects/" + project + "/main",
		"parent folders":              own + "/../../../" + other + "/projects/" + other + "/main",
		"only a parent folder":        "..",
		"the whole volume":            ".",
		"the project's root":          own,
	}
	for name, source := range cases {
		config := map[string]any{"project": source, "language": "ruby"}
		present, absent := t.TempDir(), t.TempDir()
		mkdir(t, present, source)
		found := refusal(t, present, ownedAnalysis(config))
		missing := refusal(t, absent, ownedAnalysis(config))
		if found != foreignSourceReason || missing != found {
			t.Errorf("%s: reasons %q and %q", name, found, missing)
		}
	}

	base := t.TempDir()
	config := map[string]any{"project": mkdir(t, base, own+"/main"), "language": "ruby"}
	if got := refusal(t, base, ownedAnalysis(config)); got != foreignSourceReason {
		t.Errorf("absolute path: reason %q", got)
	}
}

func TestMissingOwnerIsRefused(t *testing.T) {
	base := t.TempDir()
	mkdir(t, base, own+"/main")
	config := map[string]any{"project": own + "/main", "language": "ruby"}
	noOrganization, noProject := ownedAnalysis(config), ownedAnalysis(config)
	noOrganization.OrganizationId = uuid.Nil
	noProject.ProjectId = nil
	for _, analysis := range []codeclarity.Analysis{noOrganization, noProject} {
		if got := refusal(t, base, analysis); got != noOwnerReason {
			t.Errorf("reason %q", got)
		}
	}
}

func TestLinkOutOfTheProjectReadsLikeAMissingFolder(t *testing.T) {
	base := t.TempDir()
	root := mkdir(t, base, own)
	foreign := mkdir(t, base, other+"/projects/"+other+"/main")
	for name, target := range map[string]string{"existing": foreign, "dangling": foreign + "-gone"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		config := map[string]any{"project": own + "/" + name, "language": "ruby"}
		if got := refusal(t, base, ownedAnalysis(config)); got != missingSourceReason {
			t.Errorf("%s link: reason %q", name, got)
		}
	}
}

func TestUnusableConfigFailsCleanly(t *testing.T) {
	source := own + "/main"
	base := t.TempDir()
	mkdir(t, base, source)
	for name, config := range map[string]any{
		"no config":             nil,
		"config is a list":      []any{"x"},
		"no project":            map[string]any{"language": "ruby"},
		"project is a number":   map[string]any{"project": 1.0, "language": "ruby"},
		"no language":           map[string]any{"project": source},
		"language is empty":     map[string]any{"project": source, "language": ""},
		"language is an object": map[string]any{"project": source, "language": map[string]any{}},
	} {
		t.Run(name, func(t *testing.T) { refusal(t, base, ownedAnalysis(config)) })
	}
	refusal(t, base, codeclarity.Analysis{})
}

func TestALanguageThatIsNotAllowedFailsWithTheAllowedOnes(t *testing.T) {
	base := t.TempDir()
	mkdir(t, base, own+"/main")
	// A stand-in codeql that must never run.
	bin, ran := t.TempDir(), filepath.Join(base, "ran")
	if err := os.WriteFile(filepath.Join(bin, "codeql"), []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o700); err != nil { //nolint:gosec // G306: the stand-in must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, language := range []any{"go", "java", "csharp", "cpp", "swift", "python", "javascript,java", "", nil, 1.0} {
		got := refusal(t, base, ownedAnalysis(map[string]any{"project": own + "/main", "language": language}))
		if got != "CodeQL cannot analyze this language, choose one of: javascript-typescript, ruby" {
			t.Errorf("%v: reason %q", language, got)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("codeql ran")
	}
}
