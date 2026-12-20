package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func libraryDirectory(userData string) (string, error) {
	data, err := os.ReadFile(filepath.Join(userData, "library-location.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return filepath.Join(userData, "library"), nil
		}
		return "", err
	}
	var saved struct {
		Directory string `json:"directory"`
	}
	_ = json.Unmarshal(data, &saved)
	if saved.Directory == "" || !filepath.IsAbs(saved.Directory) {
		return "", fmt.Errorf("保存的书库位置无效，请检查 library-location.json。")
	}
	info, err := os.Stat(saved.Directory)
	if err != nil || !info.IsDir() {
		code := "INVALID_DATABASE"
		if err != nil {
			code = "ENOENT"
		}
		return "", fmt.Errorf("无法访问已设置的书库（%s）：%s", code, saved.Directory)
	}
	database, err := existingDatabase(saved.Directory)
	if err != nil {
		return "", fmt.Errorf("无法访问已设置的书库（INVALID_DATABASE）：%s", saved.Directory)
	}
	file, err := os.Stat(database)
	if err != nil || !file.Mode().IsRegular() {
		return "", fmt.Errorf("无法访问已设置的书库（INVALID_DATABASE）：%s", saved.Directory)
	}
	return saved.Directory, nil
}

func existingDatabase(directory string) (string, error) {
	current := filepath.Join(directory, "neoread.sqlite")
	if _, err := os.Stat(current); err == nil {
		return current, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	legacy := filepath.Join(directory, "reader.sqlite")
	if _, err := os.Stat(legacy); err != nil {
		return "", err
	}
	return legacy, nil
}

func saveLibraryDirectory(userData, destination string) error {
	if err := os.MkdirAll(userData, 0o700); err != nil {
		return err
	}
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	temporary := filepath.Join(userData, "library-location."+hex.EncodeToString(suffix)+".tmp")
	payload, err := json.Marshal(map[string]string{"directory": destination})
	if err != nil {
		return err
	}
	if err := os.WriteFile(temporary, append(payload, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, filepath.Join(userData, "library-location.json")); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func resetLibraryDirectory(userData string) error {
	return os.Remove(filepath.Join(userData, "library-location.json"))
}

func hasLibraryDatabase(directory string) bool {
	database, err := existingDatabase(directory)
	if err != nil {
		return false
	}
	info, err := os.Stat(database)
	return err == nil && info.Mode().IsRegular()
}

func validateLibraryDirectory(directory, binary string) error {
	if !filepath.IsAbs(directory) || strings.Contains(directory, "?") {
		return fmt.Errorf("请选择有效的绝对路径，书库路径不能包含 ?。")
	}
	if _, err := existingDatabase(directory); err != nil {
		return err
	}
	cmd := exec.Command(binary, "--data", directory, "--check-library")
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		return fmt.Errorf("%s", text)
	}
	return nil
}

func migrateLibrary(source, destination, binary string) error {
	cmd := exec.Command(binary, "--data", source, "--migrate-library", destination)
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		return fmt.Errorf("%s", text)
	}
	return nil
}

func assertSafeLibraryPath(directory, installation string) error {
	if installation == "" {
		return nil
	}
	library, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	install, err := filepath.Abs(installation)
	if err != nil {
		return err
	}
	if pathsOverlap(library, install) {
		return fmt.Errorf("书库不能放在软件安装目录里，以免升级或卸载时被误删。请换一个独立文件夹。")
	}
	return nil
}

func pathsOverlap(a, b string) bool {
	return containsPath(a, b) || containsPath(b, a)
}

func containsPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

type recoveryServer struct {
	url    string
	server *http.Server
}

func startLibraryRecoveryServer(web string) (*recoveryServer, error) {
	root, err := filepath.EvalSymlinks(web)
	if err != nil {
		return nil, err
	}
	mime := map[string]string{
		".html":  "text/html; charset=utf-8",
		".js":    "text/javascript",
		".css":   "text/css",
		".svg":   "image/svg+xml",
		".png":   "image/png",
		".woff2": "font/woff2",
		".woff":  "font/woff",
		".ico":   "image/x-icon",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := r.URL.Path
		if name == "/" {
			name = "/index.html"
		}
		file, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Clean(name)))
		if err != nil || !strings.HasPrefix(file, root+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}
		kind := mime[strings.ToLower(filepath.Ext(file))]
		if kind == "" {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = w.Write(body)
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	return &recoveryServer{url: "http://" + listener.Addr().String(), server: server}, nil
}

func (s *recoveryServer) stop() {
	if s != nil && s.server != nil {
		_ = s.server.Close()
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
