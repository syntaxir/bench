package freshproc

import (
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

var platformUUID = regexp.MustCompile(`"IOPlatformUUID" = "([^"]+)"`)

// MachineID names the machine that measures, for the manifests of a capture's parts, so that a part
// resumes only on the machine that began it: the hardware model, a host id (the first 12 hex digits
// of the SHA-256 of the platform UUID, which names the machine without publishing it), the cores and
// the memory. A field that cannot be read is "unknown".
func MachineID() string {
	model, memory, host := sysctl("hw.model"), sysctl("hw.memsize"), "unknown"
	if out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output(); err == nil {
		if m := platformUUID.FindSubmatch(out); m != nil {
			sum := sha256.Sum256(m[1])
			host = hex.EncodeToString(sum[:6])
		}
	}
	return "machine=" + model + " host=" + host + " cores=" + strconv.Itoa(runtime.NumCPU()) + " memory=" + memory
}

func sysctl(name string) string {
	out, err := exec.Command("sysctl", "-n", name).Output()
	if v := strings.TrimSpace(string(out)); err == nil && v != "" {
		return v
	}
	return "unknown"
}
