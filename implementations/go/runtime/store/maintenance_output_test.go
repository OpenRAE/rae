package store

import (
	"errors"
	"io"
	"testing"
)

type failedMaintenanceOutput struct{}

func (failedMaintenanceOutput) Write([]byte) (int, error) {
	return 0, errors.New("private host details")
}

func TestMaintenanceOutputFailuresUseSoftwareFailureStatus(t *testing.T) {
	if status := RunMaintenance(t.Context(), []string{"backup", "--help"}, failedMaintenanceOutput{}, io.Discard); status != 70 {
		t.Fatalf("help output status=%d, want 70", status)
	}
	if status := RunMaintenance(t.Context(), nil, io.Discard, failedMaintenanceOutput{}); status != 70 {
		t.Fatalf("usage output status=%d, want 70", status)
	}
}
