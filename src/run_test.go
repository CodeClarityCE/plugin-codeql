package codeclarity

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	codeclarity "github.com/CodeClarityCE/utility-types/codeclarity_db"
)

// fakeCodeQL puts a stand-in codeql first on PATH. It records each call's arguments, one per line,
// makes the database folder and writes an empty report.
func fakeCodeQL(t *testing.T) (calls func() [][]string) {
	t.Helper()
	bin := t.TempDir()
	record := filepath.Join(bin, "calls")
	script := `#!/bin/sh
printf '%s\n' "$@" "==" >>"$CODEQL_CALLS"
for arg; do
	case "$arg" in --output=*) echo '{"runs":[{"results":[]}]}' >"${arg#--output=}" ;; esac
done
if [ "$2" = create ]; then mkdir "$arg"; echo db >"$arg/codeql-database.yml"; fi
[ "$2" != "$CODEQL_FAIL" ]
`
	if err := os.WriteFile(filepath.Join(bin, "codeql"), []byte(script), 0o700); err != nil { //nolint:gosec // G306: the stand-in must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CODEQL_CALLS", record)
	return func() [][]string {
		raw, err := os.ReadFile(record) //nolint:gosec // G304: the test's own file
		if err != nil {
			return nil
		}
		var out [][]string
		for call := range strings.SplitSeq(strings.TrimSuffix(string(raw), "==\n"), "==\n") {
			out = append(out, strings.Split(strings.TrimSuffix(call, "\n"), "\n"))
		}
		return out
	}
}

func checkout(t *testing.T) string {
	t.Helper()
	source := filepath.Join(t.TempDir(), "main")
	if err := os.Mkdir(source, 0o750); err != nil {
		t.Fatal(err)
	}
	return source
}

func TestEachAllowedLanguageRunsWithoutABuild(t *testing.T) {
	for name, language := range map[string]string{
		"js": "javascript-typescript", "ts": "javascript-typescript", "javascript": "javascript-typescript",
		"typescript": "javascript-typescript", "javascript-typescript": "javascript-typescript", "ruby": "ruby",
	} {
		t.Run(name, func(t *testing.T) {
			calls := fakeCodeQL(t)
			source := checkout(t)
			target, ok := FindTarget(name)
			if !ok {
				t.Fatal("not allowed")
			}
			if out := Start(source, target, time.Now()); out.AnalysisInfo.Status != codeclarity.SUCCESS {
				t.Fatalf("status = %q", out.AnalysisInfo.Status)
			}
			got := calls()
			if len(got) != 2 {
				t.Fatalf("calls = %v", got)
			}
			database := got[0][len(got[0])-1]
			create := []string{"database", "create", "--language=" + language, "--build-mode=none", "--source-root=" + source, "--", database}
			if !slices.Equal(got[0], create) {
				t.Errorf("create = %v, want %v", got[0], create)
			}
			report := filepath.Join(filepath.Dir(database), "out.sarif")
			analyze := []string{"database", "analyze", "--format=sarif-latest", "--output=" + report, "--", database}
			if !slices.Equal(got[1], analyze) {
				t.Errorf("analyze = %v, want %v", got[1], analyze)
			}
		})
	}
}

func TestOtherLanguagesAreNotAllowed(t *testing.T) {
	for _, name := range []string{
		"go", "golang", "java", "java-kotlin", "kotlin", "csharp", "cpp", "c-cpp", "swift", "rust", "python", "py", "actions",
		"", " ", "JS", "ruby ", "javascript,java", "ruby\n--command=x", "--command=x", "../ruby",
	} {
		if _, ok := FindTarget(name); ok {
			t.Errorf("%q is allowed", name)
		}
	}
	if got := AllowedLanguages(); got != "javascript-typescript, ruby" {
		t.Errorf("allowed = %q", got)
	}
}

func TestTheOutputStaysOutsideTheCheckout(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	calls := fakeCodeQL(t)
	source := checkout(t)
	project := filepath.Dir(source)

	// The project holds its own entries with the names CodeQL's output uses.
	kept := t.TempDir()
	report := filepath.Join(kept, "report")
	if err := os.WriteFile(report, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{project, source} {
		if err := os.Symlink(report, filepath.Join(dir, "out.sarif")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(kept, filepath.Join(dir, "project-database")); err != nil {
			t.Fatal(err)
		}
	}

	target, _ := FindTarget("ruby")
	for range 2 {
		if out := Start(source, target, time.Now()); out.AnalysisInfo.Status != codeclarity.SUCCESS {
			t.Fatalf("status = %q", out.AnalysisInfo.Status)
		}
	}

	if raw, err := os.ReadFile(report); err != nil || string(raw) != "kept" { //nolint:gosec // G304: the test's own file
		t.Errorf("report = %q, %v", raw, err)
	}
	for _, dir := range []string{project, source} {
		for _, name := range []string{"out.sarif", "project-database"} {
			if info, err := os.Lstat(filepath.Join(dir, name)); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("%s in %s was replaced", name, dir)
			}
		}
	}
	if entries, _ := os.ReadDir(kept); len(entries) != 1 {
		t.Errorf("written through a link: %v", entries)
	}

	var databases []string
	for _, call := range calls() {
		if call[1] == "create" {
			databases = append(databases, call[len(call)-1])
		}
	}
	if len(databases) != 2 || databases[0] == databases[1] {
		t.Errorf("databases = %v, want two different ones", databases)
	}
	for _, database := range databases {
		if strings.HasPrefix(database, project) {
			t.Errorf("%s is inside the project", database)
		}
	}
}

func TestTheOutputFolderIsRemoved(t *testing.T) {
	for _, failing := range []string{"", "create", "analyze"} {
		t.Run("failing="+failing, func(t *testing.T) {
			temp := t.TempDir()
			t.Setenv("TMPDIR", temp)
			fakeCodeQL(t)
			t.Setenv("CODEQL_FAIL", failing)
			target, _ := FindTarget("ruby")
			source := checkout(t)
			out := Start(source, target, time.Now())
			if (out.AnalysisInfo.Status == codeclarity.SUCCESS) != (failing == "") {
				t.Errorf("status = %q", out.AnalysisInfo.Status)
			}
			for _, dir := range []string{temp, source} {
				if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
					t.Errorf("left in %s: %v, %v", dir, entries, err)
				}
			}
			if entries, _ := os.ReadDir(filepath.Dir(source)); len(entries) != 1 {
				t.Errorf("left beside the source: %v", entries)
			}
		})
	}
}
