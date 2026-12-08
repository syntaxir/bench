package freshproc

import (
	"strings"
	"testing"
)

// TestMachineID checks that the machine's name is stable and names every field.
func TestMachineID(t *testing.T) {
	id := MachineID()
	for _, k := range []string{"machine=", " host=", " cores=", " memory="} {
		if !strings.Contains(id, k) {
			t.Errorf("MachineID() = %q lacks %q", id, k)
		}
	}
	if again := MachineID(); again != id {
		t.Errorf("MachineID() = %q, then %q", id, again)
	}
}
