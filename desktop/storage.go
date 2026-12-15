package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"bokforing/app"

	"github.com/gorilla/mux"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/sqlite"
)

const (
	defaultAppDirName = "Kvittoburken"
	defaultDBFilename = "kvittoburken.db"
)

var registerSQLiteMounterOnce sync.Once

func defaultDatabasePath() (string, error) {
	docsDir, err := resolveDocumentsDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve Documents directory: %w", err)
	}
	return filepath.Join(docsDir, defaultAppDirName, defaultDBFilename), nil
}

func initDesktopStorage(fileFlag string) (string, func(), error) {
	var dbPath string
	var err error
	trimmed := strings.TrimSpace(fileFlag)
	if trimmed != "" {
		dbPath, err = filepath.Abs(trimmed)
		if err != nil {
			return "", nil, fmt.Errorf("invalid database path %q: %w", fileFlag, err)
		}
	} else {
		dbPath, err = defaultDatabasePath()
		if err != nil {
			return "", nil, err
		}
	}

	registerSQLiteMounterOnce.Do(func() {
		app.RegisterStorageRouteMounter(func(mainMux *http.ServeMux, sc storage.StorageClient, authMW func(http.Handler) http.Handler) bool {
			sqc, ok := sc.(*sqlite.SQLiteStorageClient)
			if !ok {
				return false
			}
			r := mux.NewRouter()
			if err := sqlite.RegisterRoutes(r, sqc, sqlite.DefaultRoutePrefix); err != nil {
				slog.Error("Failed to register sqlite storage routes", "error", err)
				return false
			}
			mainMux.Handle(sqlite.DefaultRoutePrefix+"/", authMW(r))
			return true
		})
	})

	_ = os.Setenv("STORAGE_PROVIDER", sqlite.DriverName)
	_ = os.Setenv(sqlite.EnvSQLiteStoragePath, dbPath)

	cleanup := func() {
		if sc, err := storage.NewStorageClient(); err == nil {
			if sqc, ok := sc.(*sqlite.SQLiteStorageClient); ok {
				_ = sqc.Close()
			}
		}
	}

	return dbPath, cleanup, nil
}
