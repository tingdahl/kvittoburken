package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"bokforing/app"
	"bokforing/companies"

	"github.com/gorilla/mux"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/sqlite"
)

const (
	defaultAppDirName = "Kvittoburken"
	defaultDBFilename = "kvittoburken.db"
)

var (
	registerSQLiteMounterOnce sync.Once
	activeStorageMgrMu        sync.RWMutex
	activeStorageMgr          *desktopStorageManager
	sqliteHeaderMagic         = []byte("SQLite format 3\x00")
)

func setActiveStorageManager(mgr *desktopStorageManager) {
	activeStorageMgrMu.Lock()
	activeStorageMgr = mgr
	activeStorageMgrMu.Unlock()
}

func resolveActiveSQLiteClient() *sqlite.SQLiteStorageClient {
	activeStorageMgrMu.RLock()
	mgr := activeStorageMgr
	activeStorageMgrMu.RUnlock()
	if mgr == nil {
		return nil
	}
	return mgr.activeClient()
}

func defaultDatabasePath() (string, error) {
	docsDir, err := resolveDocumentsDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve Documents directory: %w", err)
	}
	return filepath.Join(docsDir, defaultAppDirName, defaultDBFilename), nil
}

type startupDBResolution struct {
	Path             string
	DefaultPath      string
	MissingSavedPath string
	FromSavedConfig  bool
}

func resolveStartupDBPath(fileFlag string) (startupDBResolution, error) {
	defaultPath, err := defaultDatabasePath()
	if err != nil {
		return startupDBResolution{}, err
	}

	if trimmed := strings.TrimSpace(fileFlag); trimmed != "" {
		absFlag, err := filepath.Abs(trimmed)
		if err != nil {
			return startupDBResolution{}, fmt.Errorf("invalid database path %q: %w", fileFlag, err)
		}
		return startupDBResolution{
			Path:        absFlag,
			DefaultPath: defaultPath,
		}, nil
	}

	cfg, err := loadDesktopConfig()
	if err != nil {
		return startupDBResolution{}, err
	}

	if saved := strings.TrimSpace(cfg.DBPath); saved != "" {
		absSaved, err := filepath.Abs(saved)
		if err != nil {
			return startupDBResolution{}, fmt.Errorf("invalid configured database path %q: %w", saved, err)
		}
		if _, statErr := os.Stat(absSaved); errors.Is(statErr, os.ErrNotExist) {
			return startupDBResolution{
				DefaultPath:      defaultPath,
				MissingSavedPath: absSaved,
				FromSavedConfig:  true,
			}, nil
		}
		return startupDBResolution{
			Path:            absSaved,
			DefaultPath:     defaultPath,
			FromSavedConfig: true,
		}, nil
	}

	return startupDBResolution{
		Path:        defaultPath,
		DefaultPath: defaultPath,
	}, nil
}

func validateExistingSQLiteDB(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return errors.New("database path cannot be empty")
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return fmt.Errorf("invalid database path %q: %w", path, err)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("cannot access database file %q: %w", absPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("selected path %q is a directory, not a database file", absPath)
	}

	if info.Size() > 0 {
		if info.Size() < int64(len(sqliteHeaderMagic)) {
			return fmt.Errorf("selected file %q is not a valid SQLite database", absPath)
		}
		f, err := os.Open(absPath)
		if err != nil {
			return fmt.Errorf("cannot open database file %q: %w", absPath, err)
		}
		header := make([]byte, len(sqliteHeaderMagic))
		_, readErr := io.ReadFull(f, header)
		_ = f.Close()
		if readErr != nil || !bytes.Equal(header, sqliteHeaderMagic) {
			return fmt.Errorf("selected file %q is not a valid SQLite database", absPath)
		}
	}

	probeRaw, err := sqlite.NewSQLiteStorageClient(map[string]string{sqlite.EnvSQLiteStoragePath: absPath})
	if err != nil {
		return fmt.Errorf("failed to open SQLite database %q: %w", absPath, err)
	}
	probeClient := probeRaw.(*sqlite.SQLiteStorageClient)
	_, listErr := probeClient.ListObjects(context.Background(), "")
	_ = probeClient.Close()
	if listErr != nil {
		return fmt.Errorf("failed to read SQLite database %q: %w", absPath, listErr)
	}
	return nil
}

type desktopStorageManager struct {
	mu     sync.RWMutex
	dbPath string
	client *sqlite.SQLiteStorageClient
}

func newDesktopStorageManager(dbPath string) (*desktopStorageManager, error) {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" {
		return nil, errors.New("database path cannot be empty")
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid database path %q: %w", dbPath, err)
	}

	_ = os.Setenv("STORAGE_PROVIDER", sqlite.DriverName)
	_ = os.Setenv(sqlite.EnvSQLiteStoragePath, absPath)

	rawClient, err := sqlite.NewSQLiteStorageClient(map[string]string{sqlite.EnvSQLiteStoragePath: absPath})
	if err != nil {
		return nil, fmt.Errorf("failed to open SQLite database %q: %w", absPath, err)
	}
	sqc := rawClient.(*sqlite.SQLiteStorageClient)

	mgr := &desktopStorageManager{
		dbPath: absPath,
		client: sqc,
	}
	setActiveStorageManager(mgr)

	registerSQLiteMounterOnce.Do(func() {
		app.RegisterStorageRouteMounter(func(mainMux *http.ServeMux, sc storage.StorageClient, authMW func(http.Handler) http.Handler) bool {
			if _, ok := sc.(*sqlite.SQLiteStorageClient); !ok {
				return false
			}
			r := mux.NewRouter()
			if err := sqlite.RegisterDynamicRoutes(r, resolveActiveSQLiteClient, sqlite.DefaultRoutePrefix); err != nil {
				slog.Error("Failed to register dynamic sqlite storage routes", "error", err)
				return false
			}
			mainMux.Handle(sqlite.DefaultRoutePrefix+"/", authMW(r))
			return true
		})
	})

	return mgr, nil
}

func (m *desktopStorageManager) activeClient() *sqlite.SQLiteStorageClient {
	m.mu.RLock()
	c := m.client
	m.mu.RUnlock()
	return c
}

func (m *desktopStorageManager) Path() string {
	m.mu.RLock()
	p := m.dbPath
	m.mu.RUnlock()
	return p
}

// RunWithReadLock wraps a periodic maintenance callback so it never overlaps a live database switch/move.
func (m *desktopStorageManager) RunWithReadLock(fn func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		m.mu.RLock()
		defer m.mu.RUnlock()
		if fn == nil {
			return nil
		}
		return fn(ctx)
	}
}

func (m *desktopStorageManager) MoveDatabase(ctx context.Context, destPath string) (string, error) {
	trimmed := strings.TrimSpace(destPath)
	if trimmed == "" {
		return "", errors.New("destination database path cannot be empty")
	}
	absDest, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid destination path %q: %w", destPath, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	oldPath := m.dbPath
	if absDest == oldPath {
		return oldPath, nil
	}
	if info, statErr := os.Stat(absDest); statErr == nil && info.IsDir() {
		return "", fmt.Errorf("destination path %q is a directory", absDest)
	}

	if err := m.client.SaveAs(ctx, absDest); err != nil {
		return "", fmt.Errorf("failed to copy database to %q: %w", absDest, err)
	}

	rawNew, err := sqlite.NewSQLiteStorageClient(map[string]string{sqlite.EnvSQLiteStoragePath: absDest})
	if err != nil {
		return "", fmt.Errorf("failed to open moved database %q: %w", absDest, err)
	}
	newClient := rawNew.(*sqlite.SQLiteStorageClient)
	if _, err := newClient.ListObjects(ctx, ""); err != nil {
		_ = sqlite.ClosePath(absDest)
		return "", fmt.Errorf("failed to verify moved database %q: %w", absDest, err)
	}

	if err := saveDesktopConfig(desktopConfig{DBPath: absDest}); err != nil {
		_ = sqlite.ClosePath(absDest)
		return "", err
	}

	_ = os.Setenv(sqlite.EnvSQLiteStoragePath, absDest)
	m.client = newClient
	m.dbPath = absDest
	companies.Init()

	if err := sqlite.ClosePath(oldPath); err != nil {
		slog.Warn("Failed to close previous database handles", "path", oldPath, "error", err)
	}
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("Failed to remove previous database file after move", "path", oldPath, "error", err)
	}

	slog.Info("Moved local SQLite database", "from", oldPath, "to", absDest)
	return absDest, nil
}

func (m *desktopStorageManager) OpenDatabase(ctx context.Context, targetPath string) (string, error) {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return "", errors.New("database path cannot be empty")
	}
	absTarget, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid database path %q: %w", targetPath, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	oldPath := m.dbPath
	if absTarget == oldPath {
		return oldPath, nil
	}

	if err := validateExistingSQLiteDB(absTarget); err != nil {
		return "", err
	}

	rawNew, err := sqlite.NewSQLiteStorageClient(map[string]string{sqlite.EnvSQLiteStoragePath: absTarget})
	if err != nil {
		return "", fmt.Errorf("failed to open database %q: %w", absTarget, err)
	}
	newClient := rawNew.(*sqlite.SQLiteStorageClient)

	if err := saveDesktopConfig(desktopConfig{DBPath: absTarget}); err != nil {
		_ = sqlite.ClosePath(absTarget)
		return "", err
	}

	_ = os.Setenv(sqlite.EnvSQLiteStoragePath, absTarget)
	m.client = newClient
	m.dbPath = absTarget
	companies.Init()

	if err := sqlite.ClosePath(oldPath); err != nil {
		slog.Warn("Failed to close previous database handles", "path", oldPath, "error", err)
	}

	slog.Info("Opened existing SQLite database", "from", oldPath, "to", absTarget)
	return absTarget, nil
}

func (m *desktopStorageManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dbPath != "" {
		_ = sqlite.ClosePath(m.dbPath)
	}
	m.client = nil
}
