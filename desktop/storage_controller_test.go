package main

import (
	"context"
	"path/filepath"
	"testing"

	"bokforing/companies"

	"github.com/tingdahl/goutils/storage"
)

type stubFileDialogs struct {
	openPath string
	savePath string
}

func (s *stubFileDialogs) OpenFile(_ context.Context, _ string) (string, error) {
	return s.openPath, nil
}

func (s *stubFileDialogs) SaveFile(_ context.Context, _, _ string) (string, error) {
	return s.savePath, nil
}

func TestDesktopStorageController_LifecycleAndSaveAsSwitch(t *testing.T) {
	tmpDir := t.TempDir()
	prefsPath := filepath.Join(tmpDir, "config", "desktop.json")
	dialogs := &stubFileDialogs{}

	ctrl := NewDesktopStorageController(prefsPath, dialogs)
	t.Cleanup(func() { _ = ctrl.Close() })

	ctx := context.Background()

	// 1. First run: unconfigured
	if err := ctrl.InitFromArgsAndPrefs(""); err != nil {
		t.Fatalf("InitFromArgsAndPrefs failed: %v", err)
	}
	if st := ctrl.Status(ctx); st.Configured {
		t.Fatalf("expected unconfigured status on first run, got %+v", st)
	}

	// 2. Cancelled Save returns cancelled=true and stays unconfigured
	st, cancelled, err := ctrl.PickAndCreate(ctx)
	if err != nil || !cancelled || st.Configured {
		t.Fatalf("expected cancelled create, got st=%+v cancelled=%v err=%v", st, cancelled, err)
	}

	// 3. Create first file (without explicit extension -> .kvittoburken appended)
	file1Base := filepath.Join(tmpDir, "first-book")
	dialogs.savePath = file1Base
	st, cancelled, err = ctrl.PickAndCreate(ctx)
	if err != nil || cancelled || !st.Configured {
		t.Fatalf("PickAndCreate failed: st=%+v cancelled=%v err=%v", st, cancelled, err)
	}
	wantFile1 := file1Base + ".kvittoburken"
	if st.Path != wantFile1 {
		t.Fatalf("st.Path = %q, want %q", st.Path, wantFile1)
	}

	// Write a company into file 1
	compID, err := companies.CreateCompany(ctx, "Första AB", "556000-0001", companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED)
	if err != nil {
		t.Fatalf("CreateCompany failed: %v", err)
	}

	// 4. Save As to second file -> snapshots data and switches active file
	file2 := filepath.Join(tmpDir, "copy-book.kvittoburken")
	dialogs.savePath = file2
	st2, cancelled, err := ctrl.PickAndSaveAs(ctx)
	if err != nil || cancelled || st2.Path != file2 {
		t.Fatalf("PickAndSaveAs failed: st=%+v cancelled=%v err=%v", st2, cancelled, err)
	}

	// Verify copied company exists in file 2
	comps2, err := companies.ListCompanies(ctx, true)
	if err != nil || len(comps2) != 1 || comps2[0].Id != compID {
		t.Fatalf("expected copied company in file 2, got %+v err=%v", comps2, err)
	}

	// Add a second company only in file 2; file 1 must not see it
	if _, err := companies.CreateCompany(ctx, "Andra AB", "556000-0002", companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED); err != nil {
		t.Fatalf("CreateCompany in file 2 failed: %v", err)
	}

	// 5. Switch back to file 1 via PickAndOpen
	dialogs.openPath = wantFile1
	stBack, cancelled, err := ctrl.PickAndOpen(ctx)
	if err != nil || cancelled || stBack.Path != wantFile1 {
		t.Fatalf("PickAndOpen failed: st=%+v cancelled=%v err=%v", stBack, cancelled, err)
	}

	comps1, err := companies.ListCompanies(ctx, true)
	if err != nil || len(comps1) != 1 || comps1[0].Name != "Första AB" {
		t.Fatalf("expected only Första AB in file 1, got %+v err=%v", comps1, err)
	}

	// 6. Verify preferences persisted last opened path (wantFile1) and reload works
	ctrlReloaded := NewDesktopStorageController(prefsPath, dialogs)
	t.Cleanup(func() { _ = ctrlReloaded.Close() })
	if err := ctrlReloaded.InitFromArgsAndPrefs(""); err != nil {
		t.Fatalf("reloaded InitFromArgsAndPrefs failed: %v", err)
	}
	if relSt := ctrlReloaded.Status(ctx); !relSt.Configured || relSt.Path != wantFile1 {
		t.Fatalf("expected reloaded controller to open %q, got %+v", wantFile1, relSt)
	}

	// Confirm storage.NewStorageClient() uses active client cleanly
	if _, err := storage.NewStorageClient(); err != nil {
		t.Fatalf("storage.NewStorageClient() failed: %v", err)
	}
}
