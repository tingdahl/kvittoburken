package main

import (
	"context"
	"errors"
	"fmt"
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

const kvittoburkenFileExtension = ".kvittoburken"

// FileDialogProvider abstracts OS native Open/Save file pickers.
type FileDialogProvider interface {
	OpenFile(ctx context.Context, defaultDir string) (string, error)
	SaveFile(ctx context.Context, defaultDir, defaultFilename string) (string, error)
}

// DesktopStorageController manages single-file SQLite storage lifecycle,
// user preferences persistence, and live switching / Save-As.
type DesktopStorageController struct {
	mu           sync.RWMutex
	activeClient *sqlite.SQLiteStorageClient
	activePath   string
	prefsPath    string
	dialogs      FileDialogProvider
}

// NewDesktopStorageController creates a DesktopStorageController and registers
// SQLite's dynamic /_storage HTTP route mounter with app.
func NewDesktopStorageController(prefsPath string, dialogs FileDialogProvider) *DesktopStorageController {
	ctrl := &DesktopStorageController{
		prefsPath: prefsPath,
		dialogs:   dialogs,
	}

	storage.RegisterDriver(sqlite.DriverName, func() error {
		ctrl.mu.RLock()
		activePath := ctrl.activePath
		ctrl.mu.RUnlock()
		if activePath == "" {
			return nil
		}
		return ctrl.setStorageConstructor(activePath)
	})

	app.RegisterStorageRouteMounter(func(mainMux *http.ServeMux, _ storage.StorageClient, authMW func(http.Handler) http.Handler) bool {
		r := mux.NewRouter()
		if err := sqlite.RegisterDynamicRoutes(r, ctrl.currentClient, sqlite.DefaultRoutePrefix); err != nil {
			slog.Error("Failed to register dynamic sqlite storage routes", "error", err)
			return false
		}
		mainMux.Handle(sqlite.DefaultRoutePrefix+"/", authMW(r))
		return true
	})

	return ctrl
}

func (c *DesktopStorageController) currentClient() *sqlite.SQLiteStorageClient {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.activeClient
}

func (c *DesktopStorageController) setStorageConstructor(absPath string) error {
	storage.SetStorageConstructor(func(_ map[string]string) (storage.StorageClient, error) {
		return sqlite.NewSQLiteStorageClient(map[string]string{
			sqlite.EnvSQLiteStoragePath: absPath,
		})
	})
	return nil
}

// InitFromArgsAndPrefs attempts to open the file specified via --file flag or
// previously saved in desktop.json (only if the saved file still exists on disk).
func (c *DesktopStorageController) InitFromArgsAndPrefs(fileFlag string) error {
	trimmedFlag := strings.TrimSpace(fileFlag)
	if trimmedFlag != "" {
		absPath, err := filepath.Abs(trimmedFlag)
		if err != nil {
			return err
		}
		return c.activatePath(absPath)
	}

	prefs, err := loadDesktopPrefs(c.prefsPath)
	if err != nil {
		slog.Warn("Failed to read desktop preferences; starting unconfigured", "error", err)
		return nil
	}
	if strings.TrimSpace(prefs.StoragePath) == "" {
		return nil
	}
	fi, statErr := os.Stat(prefs.StoragePath)
	if statErr != nil || fi.IsDir() {
		slog.Warn("Saved storage file missing; prompting user to select file", "path", prefs.StoragePath)
		return nil
	}
	return c.activatePath(prefs.StoragePath)
}

// Status returns the current active storage file status.
func (c *DesktopStorageController) Status(_ context.Context) app.LocalStorageStatus {
	c.mu.RLock()
	activePath := c.activePath
	activeClient := c.activeClient
	c.mu.RUnlock()

	if activeClient == nil || activePath == "" {
		return app.LocalStorageStatus{Configured: false}
	}

	var sizeBytes int64
	if fi, err := os.Stat(activePath); err == nil {
		sizeBytes = fi.Size()
	}

	return app.LocalStorageStatus{
		Configured: true,
		Path:       activePath,
		SizeBytes:  sizeBytes,
	}
}

func (c *DesktopStorageController) defaultPickerDir() string {
	c.mu.RLock()
	activePath := c.activePath
	c.mu.RUnlock()

	if activePath != "" {
		return filepath.Dir(activePath)
	}
	home, err := os.UserHomeDir()
	if err == nil {
		docs := filepath.Join(home, "Documents")
		if fi, statErr := os.Stat(docs); statErr == nil && fi.IsDir() {
			return docs
		}
		return home
	}
	return "."
}

func ensureKvittoburkenExt(p string) string {
	if p == "" {
		return ""
	}
	if filepath.Ext(p) == "" {
		return p + kvittoburkenFileExtension
	}
	return p
}

func (c *DesktopStorageController) activatePath(rawPath string) error {
	absPath, err := filepath.Abs(strings.TrimSpace(rawPath))
	if err != nil {
		return fmt.Errorf("invalid storage path %q: %w", rawPath, err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.activeClient != nil && c.activePath == absPath {
		return nil
	}

	rawClient, err := sqlite.NewSQLiteStorageClient(map[string]string{
		sqlite.EnvSQLiteStoragePath: absPath,
	})
	if err != nil {
		return err
	}
	newClient, ok := rawClient.(*sqlite.SQLiteStorageClient)
	if !ok {
		return errors.New("unexpected storage client type")
	}

	if err := c.setStorageConstructor(absPath); err != nil {
		_ = newClient.Close()
		return err
	}

	oldClient := c.activeClient
	c.activeClient = newClient
	c.activePath = absPath
	_ = os.Setenv("STORAGE_PROVIDER", sqlite.DriverName)
	_ = os.Setenv(sqlite.EnvSQLiteStoragePath, absPath)

	companies.Init()

	if oldClient != nil && oldClient != newClient {
		_ = oldClient.Close()
	}

	if c.prefsPath != "" {
		if err := saveDesktopPrefs(c.prefsPath, desktopPrefs{StoragePath: absPath}); err != nil {
			slog.Warn("Failed to save desktop preferences", "error", err)
		}
	}

	return nil
}

// Close closes any open SQLite storage client handle.
func (c *DesktopStorageController) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.activeClient == nil {
		return nil
	}
	err := c.activeClient.Close()
	c.activeClient = nil
	c.activePath = ""
	return err
}

// PickAndOpen prompts the user to select an existing .kvittoburken file and activates it.
func (c *DesktopStorageController) PickAndOpen(ctx context.Context) (app.LocalStorageStatus, bool, error) {
	if c.dialogs == nil {
		return c.Status(ctx), false, errors.New("file dialogs unavailable")
	}
	chosen, err := c.dialogs.OpenFile(ctx, c.defaultPickerDir())
	if err != nil {
		return c.Status(ctx), false, err
	}
	if strings.TrimSpace(chosen) == "" {
		return c.Status(ctx), true, nil
	}
	if err := c.activatePath(chosen); err != nil {
		return c.Status(ctx), false, err
	}
	return c.Status(ctx), false, nil
}

// PickAndCreate prompts the user for a destination path and creates a fresh .kvittoburken file.
func (c *DesktopStorageController) PickAndCreate(ctx context.Context) (app.LocalStorageStatus, bool, error) {
	if c.dialogs == nil {
		return c.Status(ctx), false, errors.New("file dialogs unavailable")
	}
	chosen, err := c.dialogs.SaveFile(ctx, c.defaultPickerDir(), "kvittoburken"+kvittoburkenFileExtension)
	if err != nil {
		return c.Status(ctx), false, err
	}
	if strings.TrimSpace(chosen) == "" {
		return c.Status(ctx), true, nil
	}
	target := ensureKvittoburkenExt(chosen)
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return c.Status(ctx), false, err
	}

	c.mu.RLock()
	sameAsActive := c.activeClient != nil && c.activePath == absTarget
	c.mu.RUnlock()
	if sameAsActive {
		_ = c.Close()
	}
	_ = os.Remove(absTarget)

	if err := c.activatePath(absTarget); err != nil {
		return c.Status(ctx), false, err
	}
	return c.Status(ctx), false, nil
}

// PickAndSaveAs prompts for a new file path, snapshots the active database using VACUUM INTO,
// and switches the active session to the new file.
func (c *DesktopStorageController) PickAndSaveAs(ctx context.Context) (app.LocalStorageStatus, bool, error) {
	if c.dialogs == nil {
		return c.Status(ctx), false, errors.New("file dialogs unavailable")
	}
	c.mu.RLock()
	activeClient := c.activeClient
	activePath := c.activePath
	c.mu.RUnlock()

	if activeClient == nil {
		return c.Status(ctx), false, errors.New("no active storage file")
	}

	defaultName := "kvittoburken" + kvittoburkenFileExtension
	if activePath != "" {
		defaultName = filepath.Base(activePath)
	}
	chosen, err := c.dialogs.SaveFile(ctx, c.defaultPickerDir(), defaultName)
	if err != nil {
		return c.Status(ctx), false, err
	}
	if strings.TrimSpace(chosen) == "" {
		return c.Status(ctx), true, nil
	}

	target := ensureKvittoburkenExt(chosen)
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return c.Status(ctx), false, err
	}

	if absTarget == activePath {
		return c.Status(ctx), false, nil
	}

	if err := activeClient.SaveAs(ctx, absTarget); err != nil {
		return c.Status(ctx), false, err
	}

	if err := c.activatePath(absTarget); err != nil {
		return c.Status(ctx), false, err
	}
	return c.Status(ctx), false, nil
}
