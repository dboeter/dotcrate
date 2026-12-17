package ui

import (
	"os"
	"testing"

	"github.com/dboeter/dotcrate/internal/fetch/fetchtest"
)

// TestMain lets this test binary stand in for vendir (fetchtest.After).
func TestMain(m *testing.M) {
	fetchtest.Main()
	os.Exit(m.Run())
}
