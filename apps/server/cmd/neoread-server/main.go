package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"neoread.local/server/internal/diagnostics"
	"neoread.local/server/internal/neoread"
	"neoread.local/server/internal/networkprobe"
	"neoread.local/server/internal/runtimeenv"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"syscall"
	"time"
)

var neoreadVersion = "dev"
var buildCommit = "unknown"

func main() {
	data := flag.String("data", ".neoread", "local library directory")
	port := flag.String("port", "17840", "loopback port, 0 for automatic")
	web := flag.String("web", "", "built web directory")
	connector := flag.Bool("connector", true, "enable NeoRead Connector listener")
	citeCredential := flag.String("cite-credential", "", "credential file for the Word and WPS plugins")
	citePlugins := flag.String("cite-plugins", "", "directory with the Word and WPS add-in files")
	probeNetwork := flag.Bool("probe-network", false, "check ChatGPT reachability and exit without opening a library")
	logs := flag.String("logs", "", "diagnostic log directory")
	session := flag.String("session", "", "diagnostic session ID")
	migrateLibrary := flag.String("migrate-library", "", "copy a stopped library to a new directory and exit")
	installLibrary := flag.String("install-library-to", "", "copy and activate a stopped library before a Windows installer upgrade")
	installUserData := flag.String("install-user-data", "", "desktop profile in which to save the installer library location")
	legacySource := flag.String("migrate-reader-data", "", "migrate Reader application data once and exit")
	legacyCleanup := flag.String("cleanup-reader-data", "", "keep or delete the migrated Reader application data")
	legacyDirectory := flag.String("reader-data", "", "legacy application data directory for cleanup")
	retryLegacyCleanup := flag.Bool("retry-reader-cleanup", false, "explicitly retry a failed Reader data cleanup")
	shutdownOnStdin := flag.Bool("shutdown-on-stdin", false, "shut down when the desktop closes stdin")
	checkLibrary := flag.Bool("check-library", false, "validate an existing library and exit")
	desktopRuntime := flag.Bool("desktop-runtime", false, "receive desktop environment after local service readiness")
	flag.Parse()
	installerMode := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "install-library-to" || f.Name == "install-user-data" {
			installerMode = true
		}
	})
	if installerMode {
		os.Exit(runInstallerMigration(*data, *installLibrary, *installUserData, flag.Args(), os.Stdout))
	}
	if *retryLegacyCleanup && (*legacyCleanup != "delete" || *legacySource != "") {
		fmt.Fprintln(os.Stderr, "--retry-reader-cleanup requires --cleanup-reader-data delete")
		os.Exit(2)
	}
	if *checkLibrary {
		if err := neoread.ValidateLibrary(*data); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *legacySource != "" || *legacyCleanup != "" {
		if *logs == "" {
			*logs = filepath.Join(*data, ".migration-logs")
		}
		recorder, _ := diagnostics.New(*logs, *session)
		slog.SetDefault(recorder.Logger())
		var state *neoread.ReaderMigration
		var err error
		if *legacySource != "" {
			state, err = neoread.MigrateReaderData(*legacySource, *data)
		} else if *retryLegacyCleanup {
			state, err = neoread.RetryReaderCleanup(*legacyDirectory, *data)
		} else {
			state, err = neoread.CleanupReaderData(*legacyDirectory, *data, *legacyCleanup)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err = json.NewEncoder(os.Stdout).Encode(state); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *migrateLibrary != "" {
		if err := neoread.CopyLibrary(*data, *migrateLibrary); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *probeNetwork {
		_ = json.NewEncoder(os.Stdout).Encode(networkprobe.Run(context.Background()))
		return
	}
	if *desktopRuntime {
		runtimeenv.Default = runtimeenv.New(true)
	}
	http.DefaultTransport.(*http.Transport).Proxy = runtimeenv.Proxy
	root, err := filepath.Abs(*data)
	if err != nil {
		log.Fatal(err)
	}
	if *logs == "" {
		*logs = filepath.Join(root, "logs")
	}
	recorder, logErr := diagnostics.New(*logs, *session, os.Getenv("NEOREAD_TOKEN"))
	if logErr == nil {
		slog.SetDefault(recorder.Logger())
	} else {
		log.Printf("local logging unavailable: %v", logErr)
	}
	recorder.Environment = map[string]any{"mode": "server", "appVersion": neoreadVersion, "buildCommit": buildCommit, "os": goruntime.GOOS, "architecture": goruntime.GOARCH, "goVersion": goruntime.Version()}
	slog.Info("server.start", "appVersion", neoreadVersion, "buildCommit", buildCommit, "goVersion", goruntime.Version())
	runtime, err := neoread.Run(neoread.RunOptions{
		Root:           root,
		Port:           *port,
		Web:            *web,
		Token:          os.Getenv("NEOREAD_TOKEN"),
		Connector:      *connector,
		CiteCredential: *citeCredential,
		CitePlugins:    *citePlugins,
		Version:        neoreadVersion,
		Diagnostics:    recorder,
	})
	if err != nil {
		log.Fatal(err)
	}
	ready, _ := json.Marshal(map[string]string{"url": runtime.URL, "token": runtime.Token})
	fmt.Println(string(ready))
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	if *shutdownOnStdin {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop <- os.Interrupt
		}()
	}
	select {
	case <-stop:
	case <-runtime.Done():
	}
	serveErr := runtime.Err()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = runtime.Close(ctx)
	if serveErr != nil {
		log.Fatal(serveErr)
	}
}
