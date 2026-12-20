// Fair Play embeds PocketBase and serves the jukebox, admin UI and React app.
package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/nexdynamic/fair-play/internal/devmock"
	"github.com/nexdynamic/fair-play/internal/devtrace"
	"github.com/nexdynamic/fair-play/internal/jukebox"
	"github.com/nexdynamic/fair-play/internal/providers/mergeconflict"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"net/url"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if len(os.Args) == 3 && os.Args[1] == "smoke" {
		return smoke(os.Args[2])
	}
	if len(os.Args) == 4 && os.Args[1] == "smoke" && os.Args[2] == "--app" {
		return smokeApp(os.Args[3])
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	var mergeClient *http.Client
	if os.Getenv("JUKEBOX_MOCK") == "1" {
		mocks, err := configureMocks(root)
		if err != nil {
			return err
		}
		defer mocks.Close()
		mergeClient = devmock.MergeConflictClient()
	}

	cfg, err := jukebox.ConfigFromEnv(root)
	if err != nil {
		return err
	}
	// Every call out is recorded for the developer tools (host and path only).
	http.DefaultTransport = devtrace.Transport(http.DefaultTransport)
	mergeConfig, err := mergeconflict.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	app := pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir: cfg.DataDir})
	addCommands(app)
	var stop func()
	app.OnServe().BindFunc(func(e *core.ServeEvent) error {
		e.InstallerFunc = nil // Create superusers from the CLI over an admin shell.
		if err := jukebox.Prepare(e.App, cfg.Google); err != nil {
			return err
		}
		server, err := jukebox.New(cfg, e.App)
		if err != nil {
			return err
		}
		// The player address may come from stored settings, so tag it once resolved.
		if volumio, err := url.Parse(server.Cfg.Volumio); err == nil {
			devtrace.SetHost(volumio.Hostname(), "volumio")
		}
		server.BindSignIn(e.App)
		stop, err = server.Start(mergeConfig, mergeClient)
		if err != nil {
			return err
		}
		server.Routes(e)
		return e.Next()
	})
	app.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
		if stop != nil {
			stop()
			stop = nil
		}
		return e.Next()
	})
	if len(os.Args) == 1 {
		app.RootCmd.SetArgs([]string{"serve", "--http", net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))})
	}
	return app.Start()
}

func configureMocks(root string) (*devmock.Dev, error) {
	port := 8791
	if raw := os.Getenv("MOCK_VOLUMIO_PORT"); raw != "" {
		var err error
		port, err = strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65235 {
			return nil, fmt.Errorf("invalid MOCK_VOLUMIO_PORT: %q", raw)
		}
	}
	mocks, err := devmock.StartDev(port, 0, 0, 0)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "data", "mock")
	if err := os.MkdirAll(dir, 0700); err != nil {
		mocks.Close()
		return nil, err
	}
	config := filepath.Join(dir, "mock-spotify.yml")
	if err := os.WriteFile(config, []byte("disable_autoplay: false\n"), 0600); err != nil {
		mocks.Close()
		return nil, err
	}

	env := mocks.Env()
	env["JUKEBOX_HOST"] = "127.0.0.1"
	if os.Getenv("JUKEBOX_SOURCE_OWNERS") == "" {
		env["JUKEBOX_SOURCE_OWNERS"] = filepath.Join(dir, "source-owners.json")
	}
	env["SPOTIFY_DAEMON_CONFIG"] = config
	if os.Getenv("JUKEBOX_PORT") == "" {
		env["JUKEBOX_PORT"] = "8790"
	}
	if os.Getenv("JUKEBOX_DATA") == "" {
		env["JUKEBOX_DATA"] = filepath.Join(dir, "pb_data")
	}
	for key, value := range env {
		if err := os.Setenv(key, value); err != nil {
			mocks.Close()
			return nil, err
		}
	}
	return mocks, nil
}
