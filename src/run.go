package codeclarity

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	outputGenerator "github.com/CodeClarityCE/plugin-codeql/src/outputGenerator"
	output "github.com/CodeClarityCE/plugin-codeql/src/types"
	exceptionManager "github.com/CodeClarityCE/utility-types/exceptions"
)

// Start analyzes the source folder with CodeQL, without building it.
func Start(project_path string, target Target, start time.Time) output.Output {
	log.Println("Starting plugin...")

	// Execute the command and capture output
	databasePath := filepath.Join(filepath.Dir(project_path), "project-database")
	if _, err := os.Stat(databasePath); err == nil {
		log.Printf("Database exists at %s, deleting...", databasePath)
		if err := os.RemoveAll(databasePath); err != nil {
			log.Printf("Error deleting database: %v", err)
			exceptionManager.AddError("", exceptionManager.GENERIC_ERROR, "", exceptionManager.GENERIC_ERROR)
			return outputGenerator.FailureOutput(output.AnalysisInfo{}, start)
		}
		log.Printf("Database deleted successfully.")
	} else {
		log.Printf("Database does not exist at %s", databasePath)
	}
	cmd := exec.Command("codeql", target.createArgs(project_path, databasePath)...) //nolint:gosec // G204: fixed binary, allowed language, checked source folder
	_, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("Error creating database: %v", err)
		exceptionManager.AddError("", exceptionManager.GENERIC_ERROR, "", exceptionManager.GENERIC_ERROR)
		return outputGenerator.FailureOutput(output.AnalysisInfo{}, start)
	}
	log.Println("Database created successfully.")

	sarifPath := filepath.Join(filepath.Dir(project_path), "out.sarif")
	cmd = exec.Command("codeql", "database", "analyze", "--format=sarif-latest", "--output="+sarifPath, "--", databasePath) //nolint:gosec // G204: fixed binary on the plugin's own paths
	_, err = cmd.CombinedOutput()
	if err != nil {
		log.Printf("Error analyzing database: %v", err)
		exceptionManager.AddError("", exceptionManager.GENERIC_ERROR, "", exceptionManager.GENERIC_ERROR)
		return outputGenerator.FailureOutput(output.AnalysisInfo{}, start)
	}
	log.Println("Database analyzed successfully.")

	// Parse the SARIF output
	var codeQL output.CodeQL

	// Read the SARIF file from the directory codeql wrote it to.
	sarifData, err := readInDir(filepath.Dir(sarifPath), filepath.Base(sarifPath))
	if err != nil {
		log.Printf("Error reading SARIF file: %v", err)
		exceptionManager.AddError("", exceptionManager.GENERIC_ERROR, "", exceptionManager.GENERIC_ERROR)
		return outputGenerator.FailureOutput(output.AnalysisInfo{}, start)
	}
	if err := json.Unmarshal(sarifData, &codeQL); err != nil {
		log.Printf("Error unmarshalling SARIF file: %v", err)
		exceptionManager.AddError("", exceptionManager.GENERIC_ERROR, "", exceptionManager.GENERIC_ERROR)
		return outputGenerator.FailureOutput(output.AnalysisInfo{}, start)
	}

	// TODO perform analysis and fill this object
	// You can adapt its type your needs
	data := map[string]output.WorkspaceInfo{
		".": {
			Results: codeQL.Runs[0].Results,
		},
	}

	// Generate license stats
	analysisStats := outputGenerator.GenerateAnalysisStats(data)

	// Return the analysis results
	return outputGenerator.SuccessOutput(data, analysisStats, output.AnalysisInfo{}, start)
}

// readInDir reads name without leaving dir.
func readInDir(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(name)
}
