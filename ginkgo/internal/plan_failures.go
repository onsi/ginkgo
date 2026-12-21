package internal

import (
	"encoding/json"
	"os"

	"github.com/onsi/ginkgo/v2/types"
)

// ReadFailedSpecs reads the JSON report at path and returns the suite's description and the specs in it that failed
func ReadFailedSpecs(path string) (string, types.SpecReports, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	reports := []types.Report{}
	if err := json.Unmarshal(data, &reports); err != nil {
		return "", nil, err
	}
	description, failed := "", types.SpecReports{}
	for _, report := range reports {
		if description == "" {
			description = report.SuiteDescription
		}
		failed = append(failed, report.SpecReports.WithState(types.SpecStateFailureStates)...)
	}
	return description, failed, nil
}
