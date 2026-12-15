package tui

import (
	"strings"
	"testing"
)

// Another tuiagger changes the list between what is on screen and the key.
func TestEnvironmentKeysActOnWhatIsShown(t *testing.T) {
	m := modelWithStore(t)
	for _, name := range []string{"dev", "staging", "prod"} {
		if err := m.Store.AddEnvironment(name); err != nil {
			t.Fatal(err)
		}
	}
	m = gotoInfoSection(m, infoEnvironments)
	m = step(m, "j") // staging
	if err := m.Store.DeleteEnvironment("dev"); err != nil {
		t.Fatal(err)
	}
	m = step(m, "x", "y")
	if envs := m.Store.LoadEnvironments().Environments; len(envs) != 1 || envs[0].Name != "prod" {
		t.Fatalf("deleted the wrong environment: %+v", envs)
	}

	m.Store.DeleteEnvironment("prod")
	if m = step(m, "enter"); !strings.Contains(m.View(), "no longer exists") {
		t.Errorf("failure not shown:\n%s", m.View())
	}
}
