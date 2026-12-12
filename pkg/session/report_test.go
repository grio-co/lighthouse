package session

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReportKeepsFailureWithoutNewImage(t *testing.T) {
	report := NewReport(Progress{
		"linked": {containerID: "linked", oldImage: "a", newImage: "a", state: FailedState, error: errors.New("boom")},
		"fresh":  {containerID: "fresh", oldImage: "a", newImage: "a", state: ScannedState},
	})

	assert.Len(t, report.Failed(), 1)
	assert.Equal(t, "boom", report.Failed()[0].Error())
	assert.Len(t, report.Fresh(), 1)
}
