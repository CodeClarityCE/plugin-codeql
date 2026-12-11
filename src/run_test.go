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
