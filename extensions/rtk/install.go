package rtk

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// rtkReleaseVersion is the upstream rtk release installed when no usable
// `rtk` binary is present. Override with RTK_VERSION (with or without "v").
const rtkReleaseVersion = "1.4.0"

const downloadTimeout = 60 * time.Second

var installState struct {
	mu      sync.Mutex
	done    bool
	version string
	err     error
}

// ensureInstalled makes sure a usable `rtk` binary exists. The first run (for
// example when the plugin is installed on a fresh Termux) downloads the
// upstream release, verifies its checksum, extracts the binary to
// ~/opt/rtk/rtk, writes the glibc-loader wrapper ~/bin/rtk and links
// $PREFIX/bin/rtk so pig's PATH can see it.
func ensureInstalled(force bool) (string, error) {
	installState.mu.Lock()
	defer installState.mu.Unlock()
	if installState.done && !force {
		return installState.version, installState.err
	}
	if !force {
		if version, ok := localRTKVersion(); ok {
			installState.done = true
			installState.version = version
			installState.err = nil
			return version, nil
		}
	}
	version, err := downloadAndInstall()
	installState.done = true
	if err == nil {
		installState.version = version
	}
	installState.err = err
	return installState.version, installState.err
}

func localRTKVersion() (string, bool) {
	candidates := []string{}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "bin", "rtk"),
			filepath.Join(home, "opt", "rtk", "rtk"),
		)
	}
	if path, err := exec.LookPath("rtk"); err == nil {
		candidates = append(candidates, path)
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		out, err := exec.Command(candidate, "--version").Output()
		if err != nil {
			continue
		}
		version := strings.TrimPrefix(strings.TrimSpace(string(out)), "rtk ")
		if usableVersion(version) {
			return version, true
		}
	}
	return "", false
}

func usableVersion(version string) bool {
	match := versionPattern.FindStringSubmatch(version)
	if match == nil {
		return false
	}
	major, _ := parseInt(match[1])
	minor, _ := parseInt(match[2])
	return major > minMajor || (major == minMajor && minor >= minMinor)
}

func parseInt(value string) (int, int) {
	n := 0
	digits := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
		digits++
	}
	if digits == 0 {
		return 0, 0
	}
	return n, digits
}

func releaseVersion() string {
	version := strings.TrimSpace(os.Getenv("RTK_VERSION"))
	if version == "" {
		version = rtkReleaseVersion
	}
	return strings.TrimPrefix(version, "v")
}

func releaseAsset(version string) (string, bool) {
	// Termux reports GOOS=android but its userland is Linux with glibc
	// available through $PREFIX/glibc.
	if runtime.GOOS != "linux" && runtime.GOOS != "android" {
		return "", false
	}
	switch runtime.GOARCH {
	case "arm64":
		return "rtk-aarch64-unknown-linux-gnu.tar.gz", true
	case "amd64":
		return "rtk-x86_64-unknown-linux-musl.tar.gz", true
	default:
		return "", false
	}
}

func downloadAndInstall() (string, error) {
	version := releaseVersion()
	asset, ok := releaseAsset(version)
	if !ok {
		return "", fmt.Errorf("unsupported platform %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	base := "https://github.com/rtk-ai/rtk/releases/download/v" + version + "/"
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		return "", errors.New("cannot determine home directory")
	}
	prefix := os.Getenv("PREFIX")
	if prefix == "" {
		prefix = filepath.Join(home, "..", "usr")
	}
	if runtime.GOARCH == "arm64" {
		loader := filepath.Join(prefix, "glibc", "lib", "ld-linux-aarch64.so.1")
		if _, err := os.Stat(loader); err != nil {
			return "", fmt.Errorf("Termux glibc loader missing (%s); run: pkg install glibc", loader)
		}
	}

	tmpDir, err := os.MkdirTemp("", "pig-rtk-install-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)
	archivePath := filepath.Join(tmpDir, asset)
	checksumsPath := filepath.Join(tmpDir, "checksums.txt")
	if err := downloadFile(base+asset, archivePath); err != nil {
		return "", fmt.Errorf("download rtk: %w", err)
	}
	if err := downloadFile(base+"checksums.txt", checksumsPath); err != nil {
		return "", fmt.Errorf("download rtk checksums: %w", err)
	}
	if err := verifyChecksum(checksumsPath, asset, archivePath); err != nil {
		return "", err
	}

	installDir := filepath.Join(home, "opt", "rtk")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return "", err
	}
	binPath := filepath.Join(installDir, "rtk")
	tmpBin := filepath.Join(installDir, ".rtk.new")
	if err := extractRTKBinary(archivePath, tmpBin); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpBin, 0o755); err != nil {
		_ = os.Remove(tmpBin)
		return "", err
	}
	if err := os.Rename(tmpBin, binPath); err != nil {
		_ = os.Remove(tmpBin)
		return "", err
	}

	wrapper := filepath.Join(home, "bin", "rtk")
	if err := os.MkdirAll(filepath.Dir(wrapper), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(wrapper, []byte(wrapperScript(home, prefix)), 0o755); err != nil {
		return "", err
	}
	if err := linkPrefixBin(prefix, wrapper); err != nil {
		return "", err
	}
	installed, ok := localRTKVersion()
	if !ok {
		return "", errors.New("rtk installed but --version failed")
	}
	return installed, nil
}

func downloadFile(url, dest string) error {
	client := &http.Client{Timeout: downloadTimeout}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d for %s", resp.StatusCode, url)
	}
	file, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, resp.Body)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func verifyChecksum(checksumsPath, asset, archivePath string) error {
	data, err := os.ReadFile(checksumsPath)
	if err != nil {
		return err
	}
	expected := ""
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == asset {
			expected = strings.ToLower(fields[0])
			break
		}
	}
	if expected == "" {
		return fmt.Errorf("checksum for %s not found", asset)
	}
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return err
	}
	actual := hex.EncodeToString(sum.Sum(nil))
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s", asset)
	}
	return nil
}

func extractRTKBinary(archivePath, dest string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.ToSlash(hdr.Name)
		if hdr.Typeflag != tar.TypeReg || (name != "rtk" && !strings.HasSuffix(name, "/rtk")) {
			continue
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, tr)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return nil
	}
	return errors.New("rtk binary not found in release archive")
}

func wrapperScript(home, prefix string) string {
	shell := filepath.Join(prefix, "bin", "sh")
	if runtime.GOARCH == "amd64" {
		return fmt.Sprintf(`#!%s
RTK_DIR="${RTK_DIR:-%s/opt/rtk}"
[ -x "$RTK_DIR/rtk" ] || RTK_DIR=%s/opt/rtk
[ -x "$RTK_DIR/rtk" ] || { echo "rtk: missing $RTK_DIR/rtk" >&2; exit 1; }
unset LD_PRELOAD
exec "$RTK_DIR/rtk" "$@"
`, shell, home, home)
	}
	return fmt.Sprintf(`#!%s
# rtk only publishes *-unknown-linux-gnu (glibc); Termux is bionic, so run it
# through Termux glibc's loader and clear termux-exec's Bionic LD_PRELOAD.
RTK_DIR="${RTK_DIR:-%s/opt/rtk}"
[ -x "$RTK_DIR/rtk" ] || RTK_DIR=%s/opt/rtk
[ -x "$RTK_DIR/rtk" ] || { echo "rtk: missing $RTK_DIR/rtk" >&2; exit 1; }
unset LD_PRELOAD
exec "%s/glibc/lib/ld-linux-aarch64.so.1" \
  --library-path "%s/glibc/lib" "$RTK_DIR/rtk" "$@"
`, shell, home, home, prefix, prefix)
}

func linkPrefixBin(prefix, wrapper string) error {
	binDir := filepath.Join(prefix, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	link := filepath.Join(binDir, "rtk")
	if info, err := os.Lstat(link); err == nil {
		if info.Mode()&os.ModeSymlink == 0 {
			// Leave a regular file from a package manager alone.
			return nil
		}
		if target, err := os.Readlink(link); err == nil && target == wrapper {
			return nil
		}
		_ = os.Remove(link)
	}
	return os.Symlink(wrapper, link)
}
