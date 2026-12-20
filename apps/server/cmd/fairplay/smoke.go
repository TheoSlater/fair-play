package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var webAsset = regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`)

type fetcher func(path string, consume func(io.Reader) error) error

func newFetcher(client *http.Client, origin string) fetcher {
	origin = strings.TrimRight(origin, "/")
	return func(path string, consume func(io.Reader) error) error {
		response, err := client.Get(origin + path)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("%s returned HTTP %d", path, response.StatusCode)
		}
		return consume(response.Body)
	}
}

func smoke(origin string) error {
	client := &http.Client{Timeout: 10 * time.Second}
	fetch := newFetcher(client, origin)

	var queue struct {
		Session string
		Queue   []json.RawMessage
	}
	if err := fetch("/api/queue", func(r io.Reader) error { return json.NewDecoder(r).Decode(&queue) }); err != nil {
		return err
	}
	if queue.Session == "" || queue.Queue == nil {
		return fmt.Errorf("Fair Play returned an invalid queue")
	}

	var player struct{ Status string }
	if err := fetch("/api/player", func(r io.Reader) error { return json.NewDecoder(r).Decode(&player) }); err != nil {
		return err
	}
	switch player.Status {
	case "play", "pause", "stop":
	default:
		return fmt.Errorf("unexpected player status %q", player.Status)
	}

	assets, err := checkPage(fetch)
	if err != nil {
		return err
	}
	client.Timeout = 22 * time.Second
	if err := fetch("/api/events", func(r io.Reader) error {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 4096), 64<<20)
		for scanner.Scan() {
			data, ok := strings.CutPrefix(scanner.Text(), "data: ")
			if !ok {
				continue
			}
			var event struct {
				Connection struct{ Connected bool }
				Player     json.RawMessage
			}
			if json.Unmarshal([]byte(data), &event) == nil && event.Connection.Connected && len(event.Player) > 0 {
				return nil
			}
		}
		if err := scanner.Err(); err != nil {
			return fmt.Errorf("reading player events: %w", err)
		}
		return fmt.Errorf("no connected player state on SSE")
	}); err != nil {
		return err
	}
	fmt.Printf("Session %s, %d queued, player %s, %d web assets, connected SSE.\n",
		queue.Session, len(queue.Queue), player.Status, assets)
	return nil
}

// checkPage loads the web app and every compiled asset it references.
func checkPage(fetch fetcher) (int, error) {
	var page []byte
	if err := fetch("/", func(r io.Reader) (err error) {
		page, err = io.ReadAll(io.LimitReader(r, 1<<20))
		return err
	}); err != nil {
		return 0, err
	}
	if !bytes.Contains(page, []byte(`id="root"`)) {
		return 0, fmt.Errorf("the web page did not include the app root")
	}
	assets := webAsset.FindAllSubmatch(page, -1)
	hasScript := false
	for _, match := range assets {
		path := string(match[1])
		hasScript = hasScript || strings.HasSuffix(path, ".js")
		if err := fetch(path, func(r io.Reader) error {
			_, err := io.Copy(io.Discard, r)
			return err
		}); err != nil {
			return 0, err
		}
	}
	if !hasScript {
		return 0, fmt.Errorf("the page did not reference a compiled script")
	}
	return len(assets), nil
}

// smokeApp checks an install that may not have a player or an administrator
// yet: the server answers, setup reports its state and the web app loads.
func smokeApp(origin string) error {
	fetch := newFetcher(&http.Client{Timeout: 10 * time.Second}, origin)
	if err := fetch("/api/health", func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err }); err != nil {
		return err
	}
	var setup struct {
		Complete bool
		Steps    []json.RawMessage
	}
	if err := fetch("/api/setup", func(r io.Reader) error { return json.NewDecoder(r).Decode(&setup) }); err != nil {
		return err
	}
	if len(setup.Steps) == 0 {
		return fmt.Errorf("Fair Play returned no setup steps")
	}
	assets, err := checkPage(fetch)
	if err != nil {
		return err
	}
	fmt.Printf("Setup complete: %t, %d web assets.\n", setup.Complete, assets)
	return nil
}
