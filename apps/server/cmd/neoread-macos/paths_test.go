package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindRepoRootWalksParents(t *testing.T) {
	t.Setenv("NEOREAD_ROOT", "")
	root := t.TempDir()
	server := filepath.Join(root, "apps", "server", "cmd", "neoread-server")
	if err := os.MkdirAll(server, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(server, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "apps", "macos", ".mygo")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := findRepoRoot(nested)
	if err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("got %s want %s", got, root)
	}
}

func TestAcceptedImport(t *testing.T) {
	if !acceptedImport("Paper.PDF", "papers") || acceptedImport("book.epub", "papers") {
		t.Fatal("papers should accept only pdf")
	}
	if acceptedImport("book.epub", "books") || !acceptedImport("notes.pdf", "books") {
		t.Fatal("books should accept only pdf (epub is dropped)")
	}
}

func TestValidExportName(t *testing.T) {
	if !validExportName("notes.pdf") || validExportName("../notes.pdf") || validExportName("a/b.pdf") {
		t.Fatal("export name check failed")
	}
}

func TestLibraryDirectoryDefault(t *testing.T) {
	dir := t.TempDir()
	got, err := libraryDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "library") {
		t.Fatalf("got %s", got)
	}
}

func TestWindowBackground(t *testing.T) {
	if got := windowBackground("light", appearancePalettes{}, false); got != "#ffffff" {
		t.Fatal(got)
	}
	if got := windowBackground("sepia", appearancePalettes{}, false); got != "#eeede7" {
		t.Fatal(got)
	}
	if got := windowBackground("dark", appearancePalettes{PDFDarkContrast: "high"}, true); got != "#171717" {
		t.Fatal(got)
	}
	if got := windowBackground("system", appearancePalettes{}, true); got != "#211e21" {
		t.Fatal(got)
	}
}

func TestDevIsolationSeparatesUserDataDirectory(t *testing.T) {
	appData, devUserData := isolatedUserData("/Users/test/Library/Application Support/NeoRead", false, func(string) string { return "" })
	if appData != "/Users/test/Library/Application Support" {
		t.Fatalf("appData = %s", appData)
	}
	if devUserData != "/Users/test/Library/Application Support/NeoRead Dev" {
		t.Fatalf("devUserData = %s", devUserData)
	}
	_, betaDevUserData := isolatedUserData("/Users/test/Library/Application Support/NeoRead Beta", false, func(string) string { return "" })
	if betaDevUserData != "/Users/test/Library/Application Support/NeoRead Beta Dev" {
		t.Fatalf("betaDevUserData = %s", betaDevUserData)
	}
	_, alreadyDevUserData := isolatedUserData("/Users/test/Library/Application Support/NeoRead Beta Dev", false, func(string) string { return "" })
	if alreadyDevUserData != "/Users/test/Library/Application Support/NeoRead Beta Dev" {
		t.Fatalf("alreadyDevUserData = %s", alreadyDevUserData)
	}
	_, prodUserData := isolatedUserData("/Users/test/Library/Application Support/NeoRead", true, func(string) string { return "" })
	if prodUserData != "/Users/test/Library/Application Support/NeoRead" {
		t.Fatalf("prodUserData = %s", prodUserData)
	}
	iso := devIsolation(false, func(key string) string {
		if key == "NEOREAD_DEV_CONNECTOR" {
			return "1"
		}
		return ""
	})
	if !iso.enableConnector || iso.registerProtocol {
		t.Fatalf("unexpected dev isolation: %+v", iso)
	}
}
