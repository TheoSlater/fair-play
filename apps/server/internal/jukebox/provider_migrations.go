package jukebox

// Migration 3: music services and the catalogue become provider settings.
//
// Before it, which services were personal accounts came from
// source-owners.json, which also named their owners by display name; the
// Merge Conflict catalogue was always on when MERGE_CONFLICT_ORIGIN was set;
// SoundCloud was off by default. The migration keeps every existing install
// working exactly as before, through stored settings and records:
//
//   - each service in source-owners.json, or with an owner in source_access,
//     becomes a personal account (services.<id>.account = personal);
//   - owners still only named in the file are matched to people once, as the
//     old server did at start, and stored by id in source_access.owner. A
//     database where the old server already did this (its runtime marker)
//     is left alone, so an account someone let go isn't handed back;
//   - an install with any data and no JUKEBOX_DISABLED_SERVICES keeps
//     SoundCloud off, the old default;
//   - an install with Merge Conflict tracks, or MERGE_CONFLICT_ORIGIN set,
//     gets the Merge Conflict catalogue's name, id, icon and collection as
//     stored settings, and its origin when the environment has one.
//
// A fresh install has no data: nothing is written, every service is shared
// and on, and there is no catalogue. The file itself is no longer read.

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// LegacyInputs are what migration 3 reads from the deployment.
type LegacyInputs struct {
	// Owners is source-owners.json: source -> owner's display name.
	Owners map[string]string
	// DisabledSet is whether JUKEBOX_DISABLED_SERVICES is set at all.
	DisabledSet bool
	// MergeConflictOrigin is MERGE_CONFLICT_ORIGIN.
	MergeConflictOrigin string
}

// ReadLegacyInputs reads them from the environment and the working
// directory, as the old server did. Tests replace it.
var ReadLegacyInputs = func() (LegacyInputs, error) {
	path := os.Getenv("JUKEBOX_SOURCE_OWNERS")
	if path == "" {
		root, err := os.Getwd()
		if err != nil {
			return LegacyInputs{}, err
		}
		path = filepath.Join(root, "data", "source-owners.json")
	}
	owners, err := LegacySourceOwners(path)
	if err != nil {
		return LegacyInputs{}, err
	}
	_, disabled := os.LookupEnv("JUKEBOX_DISABLED_SERVICES")
	return LegacyInputs{Owners: owners, DisabledSet: disabled, MergeConflictOrigin: strings.TrimSpace(os.Getenv("MERGE_CONFLICT_ORIGIN"))}, nil
}

func migrateProviders(tx core.App) error {
	legacy, err := ReadLegacyInputs()
	if err != nil {
		return err
	}
	if err := settings.EnsureCollection(tx); err != nil {
		return err
	}
	// The environment is not consulted here: stored values only.
	store, err := settings.Open(tx, settings.Providers(), settings.Options{Getenv: func(string) (string, bool) { return "", false }})
	if err != nil {
		return err
	}
	keep := func(key string, value any) error {
		for _, entry := range store.Describe() {
			if entry.Key == key && entry.Source == settings.FromStored {
				return nil // an administrator's choice stands
			}
		}
		return store.Set(key, value, "")
	}

	existing := false
	for _, table := range []string{People, Requests, SourceAccess, libraryTracksTable} {
		var n int
		if err := tx.DB().Select("count(*)").From(table).Row(&n); err != nil {
			return err
		}
		existing = existing || n > 0
	}

	// Personal accounts and their owners, by id.
	accounts, err := tx.FindAllRecords(SourceAccess)
	if err != nil {
		return err
	}
	owned := map[string]*core.Record{}
	personal := map[string]bool{}
	for _, record := range accounts {
		source := ServiceKey(record.GetString("source"))
		owned[source] = record
		if record.GetString("owner") != "" {
			personal[source] = true
		}
	}
	for source := range legacy.Owners {
		personal[ServiceKey(source)] = true
	}
	for source := range personal {
		if _, ok := streamService(source); ok {
			if err := keep(settings.ServiceKey(source, "account"), settings.AccountPersonal); err != nil {
				return err
			}
		}
	}
	if err := ownersByID(tx, legacy.Owners, owned); err != nil {
		return err
	}

	if existing && !legacy.DisabledSet {
		if err := keep(settings.ServiceKey("soundcloud", "enabled"), false); err != nil {
			return err
		}
	}

	// The Merge Conflict catalogue.
	var mergeTracks int
	err = tx.DB().Select("count(*)").From(libraryTracksTable).
		Where(dbx.NewExp("json_extract(track, '$.service') = {:service}", dbx.Params{"service": "merge-conflict"})).Row(&mergeTracks)
	if err != nil {
		return err
	}
	var mergeRequests int
	err = tx.DB().Select("count(*)").From(Requests).
		Where(dbx.NewExp("json_extract(track, '$.service') = {:service}", dbx.Params{"service": "merge-conflict"})).Row(&mergeRequests)
	if err != nil {
		return err
	}
	if mergeTracks+mergeRequests > 0 || legacy.MergeConflictOrigin != "" {
		for _, key := range []string{settings.CatalogueName, settings.CatalogueService, settings.CatalogueIcon,
			settings.CatalogueCollection, settings.CatalogueCollectionID, settings.CatalogueMaxRecords} {
			if err := keep(key, settings.MergeConflictPreset[key]); err != nil {
				return err
			}
		}
		if origin, err := settings.CheckOrigin(legacy.MergeConflictOrigin); legacy.MergeConflictOrigin != "" && err == nil {
			if err := keep(settings.CatalogueOrigin, origin); err != nil {
				return err
			}
			if err := keep(settings.CatalogueEnabled, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// ownersByID matches the owners source-owners.json names to people, once,
// as the old server's start-up did, for accounts that still have no owner.
func ownersByID(tx core.App, owners map[string]string, accounts map[string]*core.Record) error {
	if len(owners) == 0 {
		return nil
	}
	if _, err := tx.FindRecordById(Runtime, ownersSeeded); err == nil {
		return nil // the old server already did: an account let go stays free
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	access, err := tx.FindCollectionByNameOrId(SourceAccess)
	if err != nil {
		return err
	}
	for source, name := range owners {
		source = ServiceKey(source)
		name = strings.TrimSpace(name)
		record := accounts[source]
		if name == "" || (record != nil && record.GetString("owner") != "") {
			continue
		}
		var match []*core.Record
		err := tx.RecordQuery(People).
			AndWhere(dbx.NewExp(`lower(name) = lower({:name}) OR lower(fullName) = lower({:name}) OR lower(fullName) LIKE lower({:name}) || ' %'`,
				dbx.Params{"name": name})).
			OrderBy("guest ASC").AndOrderBy("(lower(name) = lower({:name})) DESC").Limit(1).
			Bind(dbx.Params{"name": name}).All(&match)
		if err != nil {
			return err
		}
		if len(match) == 0 {
			continue // nobody by that name: the account stays free to claim
		}
		if record == nil {
			record = core.NewRecord(access)
			record.Set("source", source)
			record.Set("session", "")
		}
		record.Set("owner", match[0].Id)
		if err := tx.Save(record); err != nil {
			return err
		}
	}
	return nil
}

// libraryTracksTable is the library_tracks collection.
const libraryTracksTable = "library_tracks"
