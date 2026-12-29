package inspect

import (
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/history"
)

// Result is the local hash and signature check for one PKG.
type Result struct {
	SHA256  string
	Size    int64
	Inspect history.Inspect
}

var (
	statusRe = regexp.MustCompile(`(?m)^\s*Status:\s*(.+)$`)
	signerRe = regexp.MustCompile(`(?m)^\s*1\.\s+(.+?)\s+\(([A-Z0-9]+)\)\s*$`)
	expireRe = regexp.MustCompile(`(?m)^\s*Expires:\s*(.+)$`)
)

// Run hashes the PKG and, on macOS, checks its installer signature.
func Run(path string) (Result, error) {
	sum, size, err := artifact.HashFile(path)
	if err != nil {
		return Result{}, err
	}
	out := Result{SHA256: sum, Size: size}
	out.Inspect = signature(path)
	return out, nil
}

func signature(path string) history.Inspect {
	now := time.Now().UTC()
	insp := history.Inspect{CheckedAt: now}
	if runtime.GOOS != "darwin" {
		insp.Status = "unavailable"
		insp.Pkgutil = "pkgutil is available on macOS"
		return insp
	}
	bin, err := exec.LookPath("pkgutil")
	if err != nil {
		insp.Status = "unavailable"
		insp.Pkgutil = "pkgutil not found"
		return insp
	}
	cmd := exec.Command(bin, "--check-signature", path)
	raw, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(raw))
	insp.Pkgutil = firstLineStatus(text)
	if text == "" && err != nil {
		insp.Status = "error"
		insp.Error = err.Error()
		return insp
	}
	return parseSignature(text, err, now)
}

func parseSignature(text string, runErr error, now time.Time) history.Inspect {
	insp := history.Inspect{CheckedAt: now, Pkgutil: firstLineStatus(text)}
	status := ""
	if m := statusRe.FindStringSubmatch(text); len(m) == 2 {
		status = strings.TrimSpace(m[1])
		insp.Pkgutil = status
	}
	switch {
	case strings.Contains(strings.ToLower(status), "no signature"):
		signed := false
		insp.Signed = &signed
		insp.Status = "unsigned"
		return insp
	case strings.Contains(strings.ToLower(status), "signed"):
		signed := true
		insp.Signed = &signed
		insp.Status = "signed"
	case runErr != nil:
		insp.Status = "error"
		insp.Error = strings.TrimSpace(text)
		if insp.Error == "" {
			insp.Error = runErr.Error()
		}
		return insp
	default:
		insp.Status = "error"
		insp.Error = strings.TrimSpace(text)
		if insp.Error == "" {
			insp.Error = "pkgutil returned no signature status"
		}
		return insp
	}
	if m := signerRe.FindStringSubmatch(text); len(m) == 3 {
		insp.Signer = strings.TrimSpace(m[1])
		insp.TeamID = m[2]
	}
	if m := expireRe.FindStringSubmatch(text); len(m) == 2 {
		if ts, err := parsePkgutilTime(strings.TrimSpace(m[1])); err == nil {
			insp.CertExpiresAt = ts
		}
	}
	return insp
}

func firstLineStatus(text string) string {
	if m := statusRe.FindStringSubmatch(text); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}

func parsePkgutilTime(s string) (time.Time, error) {
	layouts := []string{
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05 MST",
		time.RFC3339,
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unparsed time %q", s)
}
