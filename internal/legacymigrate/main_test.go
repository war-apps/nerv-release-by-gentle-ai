package legacymigrate

import (
	"os"
	"testing"

	"github.com/war-apps/nerv-release-by-gentle-ai/internal/testenv"
)

// TestMain points AppData and XDG_CONFIG_HOME at a scratch directory, so
// no test can reach the real user configuration.
func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }
