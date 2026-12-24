package fetchplugin

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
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

//go:embed fetch.sh
var fetchScript []byte

const (
	// The obscura Android arm64 bundle (obscura + obscura-worker + libc++_shared.so)
	// is published once as a GitHub release asset of pig-extensions.
	obscuraReleaseURL = "https://github.com/linuxwff789/pig-extensions/releases/download/fetch-v1.0.0/obscura-aarch64-android.tar.gz"
	obscuraSHA256     = "c830eb9d94a8171d6f84bf5e1cfcdd4a3f90e915ec83e199dee4233062d5f114"
	obscuraMaxBytes   = 160 << 20
	fetchCacheTTL     = 6 * time.Hour
)

type pluginState struct {
	Dir     string
	Version string
}

var (
	installMu sync.Mutex
	lastErr   error
)

func pluginDir() string {
	if v := strings.TrimSpace(os.Getenv("FETCH_PLUGIN_DIR")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		return "."
	}
	return filepath.Join(home, ".pig", "state", "fetch-plugin")
}

func cacheDir() string {
	if v := strings.TrimSpace(os.Getenv("FETCH_CACHE_DIR")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".cache", "fetch")
}

func scriptPath() string { return filepath.Join(pluginDir(), "fetch.sh") }

func joinLines(lines []string) string { return strings.Join(lines, "\n") }

func writeScript() (string, error) {
	dir := pluginDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := scriptPath()
	old, err := os.ReadFile(path)
	if err == nil && string(old) == string(fetchScript) {
		return path, nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, fetchScript, 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return path, nil
}

func resolveBash() string {
	if p, err := exec.LookPath("bash"); err == nil && p != "" {
		return p
	}
	candidates := []string{}
	if prefix := os.Getenv("PREFIX"); prefix != "" {
		candidates = append(candidates, filepath.Join(prefix, "bin", "bash"))
	}
	candidates = append(candidates, "/data/data/com.termux/files/usr/bin/bash", "/bin/bash", "/usr/bin/bash")
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func obscuraCandidates() []string {
	var dirs []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		for _, d := range dirs {
			if d == p {
				return
			}
		}
		dirs = append(dirs, p)
	}
	add(os.Getenv("FETCH_OBSCURA_DIR"))
	add(filepath.Join(pluginDir(), "obscura"))
	home := os.Getenv("HOME")
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		home = h
	}
	if home != "" {
		add(filepath.Join(home, "opt", "obscura"))
		add(filepath.Join(home, "tmp", "ob-stealth"))
		add(filepath.Join(home, "tmp", "ob-final2"))
	}
	return dirs
}

func dirHasObscura(dir string) bool {
	bin := filepath.Join(dir, "obscura")
	st, err := os.Stat(bin)
	if err != nil || st.IsDir() || st.Size() < 1<<20 {
		return false
	}
	if st.Mode()&0o111 == 0 {
		return false
	}
	// libc++_shared.so lives next to obscura in the bundle directory.
	if _, err := os.Stat(filepath.Join(dir, "libc++_shared.so")); err == nil {
		return true
	}
	if prefix := os.Getenv("PREFIX"); prefix != "" {
		if _, err := os.Stat(filepath.Join(prefix, "lib", "libc++_shared.so")); err == nil {
			return true
		}
	}
	return false
}

func findExistingObscura() (pluginState, error) {
	for _, d := range obscuraCandidates() {
		if dirHasObscura(d) {
			return pluginState{Dir: d, Version: "bundled"}, nil
		}
	}
	return pluginState{}, errors.New("obscura not found")
}

// ensureObscura locates a usable obscura bundle or downloads and unpacks the
// bundled release asset into the plugin state directory. force re-downloads.
func ensureObscura(force bool) (pluginState, error) {
	installMu.Lock()
	defer installMu.Unlock()

	if !force {
		if st, err := findExistingObscura(); err == nil {
			return st, nil
		}
		// Do not try to download on non-arm64 or on unsupported OSes.
		if runtime.GOARCH != "arm64" || (runtime.GOOS != "android" && runtime.GOOS != "linux") {
			lastErr = fmt.Errorf("obscura bundle is built for android/arm64 only (this host is %s/%s); curl and DeepSeek lanes still work", runtime.GOOS, runtime.GOARCH)
			return pluginState{}, lastErr
		}
		if os.Getenv("FETCH_PLUGIN_NO_DOWNLOAD") == "1" {
			lastErr = errors.New("obscura not installed (auto-download disabled by FETCH_PLUGIN_NO_DOWNLOAD=1); run /fetch install")
			return pluginState{}, lastErr
		}
	}

	target := filepath.Join(pluginDir(), "obscura")
	if err := os.MkdirAll(pluginDir(), 0o755); err != nil {
		lastErr = err
		return pluginState{}, err
	}
	if err := downloadAndInstallObscura(target); err != nil {
		lastErr = err
		return pluginState{}, err
	}
	if !dirHasObscura(target) {
		lastErr = errors.New("obscura extracted but is not usable")
		return pluginState{}, lastErr
	}
	return pluginState{Dir: target, Version: "bundled"}, nil
}

func downloadAndInstallObscura(target string) error {
	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Get(obscuraReleaseURL)
	if err != nil {
		return fmt.Errorf("下载 obscura 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 obscura 失败: HTTP %d", resp.StatusCode)
	}
	tmpRoot, err := os.MkdirTemp(pluginDir(), ".obscura-dl-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpRoot)
	archivePath := filepath.Join(tmpRoot, "obscura.tar.gz")
	f, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, obscuraMaxBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written > obscuraMaxBytes {
		return errors.New("obscura 下载超过大小上限")
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != obscuraSHA256 {
		return fmt.Errorf("obscura 校验失败: sha256 %s", got)
	}

	extractDir := filepath.Join(tmpRoot, "obscura")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return err
	}
	if err := extractObscura(archivePath, extractDir); err != nil {
		return err
	}
	// Replace the target atomically enough: build side-by-side, drop old, rename.
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return os.Rename(extractDir, target)
}

func extractObscura(archivePath, dst string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	allowed := map[string]bool{"obscura": true, "obscura-worker": true, "libc++_shared.so": true}
	seen := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.Base(hdr.Name)
		if !allowed[name] {
			continue
		}
		outPath := filepath.Join(dst, name)
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(tr, 256<<20)); err != nil {
			_ = out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		seen++
	}
	if !allowed["obscura"] || seen < 2 {
		return errors.New("obscura 压缩包内容不完整")
	}
	return nil
}
