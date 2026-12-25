package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"sync"
	"testing"
	"time"

	"bokforing/common"
	"github.com/tingdahl/goutils/storage"
	"google.golang.org/protobuf/proto"
)

type raceIncomingStorage struct {
	*storage.MockStorageClient
	mu         sync.Mutex
	timestamps map[string]time.Time
	// optional barrier for forcing two pods to collide on first catalog CAS write
	casBarrier chan struct{}
	casWaiting int
}

func newRaceIncomingStorage() *raceIncomingStorage {
	return &raceIncomingStorage{
		MockStorageClient: storage.NewMockStorageClient(),
		timestamps:        make(map[string]time.Time),
	}
}

func (m *raceIncomingStorage) ListObjects(ctx context.Context, prefix string) ([]storage.StorageObject, error) {
	objects, err := m.MockStorageClient.ListObjects(ctx, prefix)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range objects {
		if ts, ok := m.timestamps[objects[i].Key]; ok {
			objects[i].LastModified = ts
		}
	}
	return objects, nil
}

func (m *raceIncomingStorage) WriteObjectIfRevisionMatch(ctx context.Context, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	barrier := m.casBarrier
	if barrier != nil && revision == "" {
		m.casWaiting++
		if m.casWaiting == 2 {
			close(barrier)
			m.casBarrier = nil
		}
	}
	m.mu.Unlock()

	if barrier != nil && revision == "" {
		<-barrier
	}
	return m.MockStorageClient.WriteObjectIfRevisionMatch(ctx, object, data, revision)
}

func TestExtractIncomingObjectInfo(t *testing.T) {
	fallbackTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	name, ts, ok := ExtractIncomingObjectInfo(storage.StorageObject{
		Key:          "incoming_attachments/12345/1766412345678_550e8400-e29b-41d4-a716-446655440000_Kvitto_ICA.pdf",
		LastModified: fallbackTime,
	})
	if !ok {
		t.Fatal("expected valid extraction")
	}
	if name != "Kvitto_ICA.pdf" {
		t.Fatalf("expected Kvitto_ICA.pdf, got %q", name)
	}
	if ts != 1766412345678 {
		t.Fatalf("expected ts 1766412345678, got %d", ts)
	}

	name2, ts2, ok2 := ExtractIncomingObjectInfo(storage.StorageObject{
		Key:          "incoming_attachments/12345/manual_receipt.jpg",
		LastModified: fallbackTime,
	})
	if !ok2 || name2 != "manual_receipt.jpg" || ts2 != fallbackTime.UnixMilli() {
		t.Fatalf("unexpected fallback result: ok=%v name=%q ts=%d", ok2, name2, ts2)
	}
}

func TestIngestIncomingAttachments_Success(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	compID := "555001"
	pdfKey := common.IncomingAttachmentsPrefix(compID) + "1766412345001_550e8400-e29b-41d4-a716-446655440001_invoice.pdf"
	pngKey := common.IncomingAttachmentsPrefix(compID) + "1766412345002_550e8400-e29b-41d4-a716-446655440002_receipt.png"
	jpgKey := common.IncomingAttachmentsPrefix(compID) + "1766412345003_550e8400-e29b-41d4-a716-446655440003_photo.jpg"

	pdfData := []byte("%PDF-1.4\nhello invoice\n%%EOF\n")
	pngData := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, []byte("pngbody")...)
	jpgData := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("jpgbody")...)

	t0 := time.Now().Add(-3 * time.Minute)
	_, _ = mockStore.WriteRawObject(ctx, pdfKey, pdfData)
	_, _ = mockStore.WriteRawObject(ctx, pngKey, pngData)
	_, _ = mockStore.WriteRawObject(ctx, jpgKey, jpgData)
	mockStore.timestamps[pdfKey] = t0
	mockStore.timestamps[pngKey] = t0.Add(time.Minute)
	mockStore.timestamps[jpgKey] = t0.Add(2 * time.Minute)

	fc, err := CreateFilesClient(ctx, compID)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}

	ingested, err := fc.IngestIncomingAttachments(ctx, compID, []byte("user-1"))
	if err != nil {
		t.Fatalf("IngestIncomingAttachments failed: %v", err)
	}
	if ingested != 3 {
		t.Fatalf("expected 3 ingested files, got %d", ingested)
	}

	ready := fc.GetFiles()
	if len(ready) != 3 {
		t.Fatalf("expected 3 ready files in catalog, got %d", len(ready))
	}
	if ready[0].Name != "invoice.pdf" || ready[0].CreatedAtUnixMs != 1766412345001 || ready[0].Reference.Type != ReferenceType_UNASSIGNED {
		t.Fatalf("unexpected first file metadata: %+v", ready[0])
	}
	if ready[1].Name != "receipt.png" || ready[2].Name != "photo.jpg" {
		t.Fatalf("unexpected ingestion order: %s, %s", ready[1].Name, ready[2].Name)
	}

	gotPDF, err := fc.ReadFileContent(ctx, ready[0].FileId)
	if err != nil || string(gotPDF) != string(pdfData) {
		t.Fatalf("stored PDF content mismatch: err=%v got=%q", err, string(gotPDF))
	}

	remaining, _ := mockStore.ListObjects(ctx, common.IncomingAttachmentsPrefix(compID))
	if len(remaining) != 0 {
		t.Fatalf("expected incoming prefix empty after ingest, got %+v", remaining)
	}
}

func TestIngestIncomingAttachments_ConcurrentMultiPod(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	mockStore.casBarrier = make(chan struct{})
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	compID := "555002"
	key := common.IncomingAttachmentsPrefix(compID) + "1766412345999_550e8400-e29b-41d4-a716-446655440099_shared.pdf"
	pdfData := []byte("%PDF-1.7\nconcurrent test\n%%EOF\n")
	_, _ = mockStore.WriteRawObject(ctx, key, pdfData)

	fc1, _ := CreateFilesClient(ctx, compID)
	fc2, _ := CreateFilesClient(ctx, compID)

	var (
		wg            sync.WaitGroup
		count1, count2 int
		err1, err2     error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		count1, err1 = fc1.IngestIncomingAttachments(ctx, compID, []byte("pod-1"))
	}()
	go func() {
		defer wg.Done()
		count2, err2 = fc2.IngestIncomingAttachments(ctx, compID, []byte("pod-2"))
	}()
	wg.Wait()

	if err1 != nil || err2 != nil {
		t.Fatalf("expected no errors from concurrent pods, got err1=%v err2=%v", err1, err2)
	}
	if count1+count2 != 1 {
		t.Fatalf("expected exactly 1 pod to ingest the file, got count1=%d count2=%d", count1, count2)
	}

	verifyClient, _ := CreateFilesClient(ctx, compID)
	if len(verifyClient.GetFiles()) != 1 {
		t.Fatalf("expected exactly 1 catalog entry, got %d", len(verifyClient.GetFiles()))
	}
	got, err := verifyClient.ReadFileContent(ctx, verifyClient.GetFiles()[0].FileId)
	if err != nil || string(got) != string(pdfData) {
		t.Fatalf("raw bytes mismatch: err=%v got=%q", err, string(got))
	}
	remaining, _ := mockStore.ListObjects(ctx, common.IncomingAttachmentsPrefix(compID))
	if len(remaining) != 0 {
		t.Fatalf("expected incoming object deleted after successful ingest, got %+v", remaining)
	}
}

func TestIngestIncomingAttachments_AlreadyReadyAndInProgress(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	compID := "555003"
	fc, _ := CreateFilesClient(ctx, compID)

	pdfData := []byte("%PDF-1.4\nexisting\n%%EOF\n")
	readyKey := common.IncomingAttachmentsPrefix(compID) + "1766412300001_550e8400-e29b-41d4-a716-446655440010_already.pdf"
	inProgressKey := common.IncomingAttachmentsPrefix(compID) + "1766412300002_550e8400-e29b-41d4-a716-446655440011_inflight.pdf"
	_, _ = mockStore.WriteRawObject(ctx, readyKey, pdfData)
	_, _ = mockStore.WriteRawObject(ctx, inProgressKey, pdfData)

	// Seed catalog with 1 READY and 1 recent PENDING entry (with old CreatedAtUnixMs but fresh UpdatedAtUnixMs)
	now := time.Now().UnixMilli()
	_ = fc.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		doc.Files = append(doc.Files,
			&FileMetadataProto{
				FileId:          1,
				Name:            "already.pdf",
				SizeBytes:       int64(len(pdfData)),
				Status:          FileStatus_FILE_STATUS_READY,
				CreatedAtUnixMs: 1766412300001,
				UpdatedAtUnixMs: now,
			},
			&FileMetadataProto{
				FileId:          2,
				Name:            "inflight.pdf",
				SizeBytes:       int64(len(pdfData)),
				Status:          FileStatus_FILE_STATUS_PENDING,
				CreatedAtUnixMs: 1766412300002,
				UpdatedAtUnixMs: now,
			},
		)
		return nil
	})

	ingested, err := fc.IngestIncomingAttachments(ctx, compID, []byte("pod-2"))
	if err != nil {
		t.Fatalf("IngestIncomingAttachments failed: %v", err)
	}
	if ingested != 0 {
		t.Fatalf("expected 0 newly ingested files, got %d", ingested)
	}

	// Already-ready leftover should be deleted
	if _, _, err := mockStore.ReadRawObject(ctx, readyKey); err == nil {
		t.Errorf("expected leftover already-ready incoming object to be deleted")
	}
	// In-progress incoming object MUST remain untouched
	if _, _, err := mockStore.ReadRawObject(ctx, inProgressKey); err != nil {
		t.Errorf("expected in-progress incoming object to remain intact, got err=%v", err)
	}
	// Still only 2 catalog entries (no duplicates)
	verifyClient, _ := CreateFilesClient(ctx, compID)
	if len(verifyClient.data.Files) != 2 {
		t.Fatalf("expected 2 total catalog entries, got %d", len(verifyClient.data.Files))
	}
}

func TestIngestIncomingAttachments_InvalidAndOversizedCleanedUp(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	compID := "555004"
	spoofKey := common.IncomingAttachmentsPrefix(compID) + "1766412345001_550e8400-e29b-41d4-a716-446655440001_spoof.pdf"
	bigKey := common.IncomingAttachmentsPrefix(compID) + "1766412345002_550e8400-e29b-41d4-a716-446655440002_big.pdf"
	goodKey := common.IncomingAttachmentsPrefix(compID) + "1766412345003_550e8400-e29b-41d4-a716-446655440003_good.pdf"

	_, _ = mockStore.WriteRawObject(ctx, spoofKey, []byte("MZnotapdf"))
	bigData := make([]byte, MaxIncomingAttachmentSizeBytes+1)
	copy(bigData, []byte("%PDF-1.4\n"))
	_, _ = mockStore.WriteRawObject(ctx, bigKey, bigData)
	_, _ = mockStore.WriteRawObject(ctx, goodKey, []byte("%PDF-1.4\nvalid\n%%EOF\n"))

	fc, _ := CreateFilesClient(ctx, compID)
	ingested, err := fc.IngestIncomingAttachments(ctx, compID, []byte("user-1"))
	if err != nil {
		t.Fatalf("IngestIncomingAttachments failed: %v", err)
	}
	if ingested != 1 {
		t.Fatalf("expected only 1 valid file ingested, got %d", ingested)
	}

	remaining, _ := mockStore.ListObjects(ctx, common.IncomingAttachmentsPrefix(compID))
	if len(remaining) != 0 {
		t.Fatalf("expected invalid/oversized/ingested objects cleaned up, got %+v", remaining)
	}
}

func TestRunIncomingMaintenance_DeletesAfter90Days(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})
	t.Setenv(common.EnvIncomingEmailDomain, "email.kvittoburken.se")

	ctx := context.Background()
	oldKey := fmt.Sprintf("%s/999999/1_550e8400-e29b-41d4-a716-446655440001_old.pdf", common.IncomingAttachmentsPathPrefix)
	newKey := fmt.Sprintf("%s/999999/2_550e8400-e29b-41d4-a716-446655440002_new.pdf", common.IncomingAttachmentsPathPrefix)
	_, _ = mockStore.WriteRawObject(ctx, oldKey, []byte("%PDF-1.4"))
	_, _ = mockStore.WriteRawObject(ctx, newKey, []byte("%PDF-1.4"))
	mockStore.timestamps[oldKey] = time.Now().Add(-91 * 24 * time.Hour)
	mockStore.timestamps[newKey] = time.Now().Add(-10 * 24 * time.Hour)

	if err := RunIncomingMaintenance(ctx); err != nil {
		t.Fatalf("RunIncomingMaintenance failed: %v", err)
	}
	if _, _, err := mockStore.ReadRawObject(ctx, oldKey); err == nil {
		t.Errorf("expected >90d incoming object deleted")
	}
	if _, _, err := mockStore.ReadRawObject(ctx, newKey); err != nil {
		t.Errorf("expected <90d incoming object preserved")
	}
}

func TestSetThumbnail_ValidAndInvalid(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	fc, _ := CreateFilesClient(ctx, "555005")
	meta, _ := fc.AddFile(ctx, &FileMetadataProto{Name: "doc.pdf", SizeBytes: 100}, []byte("u1"))

	webp := append([]byte("RIFF\x00\x00\x00\x00WEBP"), []byte("VP8Xdata")...)
	png := append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, []byte("data")...)
	jpg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("data")...)

	for _, thumb := range [][]byte{webp, png, jpg} {
		if err := fc.SetThumbnail(ctx, meta.FileId, thumb, []byte("u1")); err != nil {
			t.Fatalf("expected valid thumbnail to succeed, got %v", err)
		}
	}

	if got := fc.GetFile(meta.FileId).Thumbnail; string(got) != string(jpg) {
		t.Fatalf("expected latest thumbnail saved, got %x", got)
	}

	// Invalid inputs
	if err := fc.SetThumbnail(ctx, meta.FileId, []byte("not-an-image"), []byte("u1")); !errors.Is(err, ErrInvalidThumbnail) {
		t.Fatalf("expected ErrInvalidThumbnail, got %v", err)
	}
	if err := fc.SetThumbnail(ctx, meta.FileId, nil, []byte("u1")); !errors.Is(err, ErrInvalidThumbnail) {
		t.Fatalf("expected ErrInvalidThumbnail for empty, got %v", err)
	}
	oversized := make([]byte, MaxThumbnailSizeBytes+1)
	copy(oversized, png)
	if err := fc.SetThumbnail(ctx, meta.FileId, oversized, []byte("u1")); !errors.Is(err, ErrInvalidThumbnail) {
		t.Fatalf("expected ErrInvalidThumbnail for oversized, got %v", err)
	}
	if err := fc.SetThumbnail(ctx, 9999, webp, []byte("u1")); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("expected ErrFileNotFound, got %v", err)
	}
}

func TestIngestIncomingAttachments_OptimizesLargeImages(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	compID := "555006"

	// Build a large noisy JPEG (3000x2000)
	jpgSrc := makeNoisyImage(3000, 2000, 11)
	jpgRaw := encodeJPEGBytes(t, jpgSrc, 95)
	jpgKey := common.IncomingAttachmentsPrefix(compID) + "1766412346001_550e8400-e29b-41d4-a716-446655440001_bigphoto.jpg"

	// Build a large transparent PNG (2400x3200 with noisy center so PNG > 1 MiB)
	rng := rand.New(rand.NewSource(19))
	pngSrc := image.NewNRGBA(image.Rect(0, 0, 2400, 3200))
	for y := 300; y < 1700; y++ {
		for x := 200; x < 2200; x++ {
			idx := pngSrc.PixOffset(x, y)
			pngSrc.Pix[idx] = uint8(rng.Intn(256))
			pngSrc.Pix[idx+1] = uint8(rng.Intn(256))
			pngSrc.Pix[idx+2] = uint8(rng.Intn(256))
			pngSrc.Pix[idx+3] = 255
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, pngSrc); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	pngKey := common.IncomingAttachmentsPrefix(compID) + "1766412346002_550e8400-e29b-41d4-a716-446655440002_bigscan.png"

	// Corrupt oversized image (> 3 MiB) should be rejected and deleted
	badKey := common.IncomingAttachmentsPrefix(compID) + "1766412346003_550e8400-e29b-41d4-a716-446655440003_corrupt.jpg"
	badData := make([]byte, MaxImageUploadSizeBytes+4096)
	copy(badData, jpegMagicHeader)

	t0 := time.Now().Add(-3 * time.Minute)
	_, _ = mockStore.WriteRawObject(ctx, jpgKey, jpgRaw)
	_, _ = mockStore.WriteRawObject(ctx, pngKey, pngBuf.Bytes())
	_, _ = mockStore.WriteRawObject(ctx, badKey, badData)
	mockStore.timestamps[jpgKey] = t0
	mockStore.timestamps[pngKey] = t0.Add(time.Minute)
	mockStore.timestamps[badKey] = t0.Add(2 * time.Minute)

	fc, err := CreateFilesClient(ctx, compID)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}
	ingested, err := fc.IngestIncomingAttachments(ctx, compID, []byte("user-1"))
	if err != nil {
		t.Fatalf("IngestIncomingAttachments failed: %v", err)
	}
	if ingested != 2 {
		t.Fatalf("expected 2 valid optimized images ingested, got %d", ingested)
	}

	ready := fc.GetFiles()
	if len(ready) != 2 {
		t.Fatalf("expected 2 ready files, got %d", len(ready))
	}
	if ready[0].Name != "bigphoto.jpg" {
		t.Fatalf("expected first file bigphoto.jpg, got %q", ready[0].Name)
	}
	if ready[1].Name != "bigscan.jpg" {
		t.Fatalf("expected PNG converted to bigscan.jpg, got %q", ready[1].Name)
	}

	for _, meta := range ready {
		if meta.SizeBytes > MaxImageUploadSizeBytes {
			t.Fatalf("file %s size %d exceeds limit %d", meta.Name, meta.SizeBytes, MaxImageUploadSizeBytes)
		}
		stored, err := fc.ReadFileContent(ctx, meta.FileId)
		if err != nil {
			t.Fatalf("ReadFileContent(%d) failed: %v", meta.FileId, err)
		}
		if int64(len(stored)) != meta.SizeBytes {
			t.Fatalf("file %s catalog SizeBytes %d != stored len %d", meta.Name, meta.SizeBytes, len(stored))
		}
		if _, format, err := image.DecodeConfig(bytes.NewReader(stored)); err != nil || format != "jpeg" {
			t.Fatalf("file %s expected valid jpeg, got format=%q err=%v", meta.Name, format, err)
		}
	}

	// Verify transparent corner of converted PNG was flattened to white
	convertedBytes, _ := fc.ReadFileContent(ctx, ready[1].FileId)
	decoded, err := jpeg.Decode(bytes.NewReader(convertedBytes))
	if err != nil {
		t.Fatalf("jpeg.Decode failed: %v", err)
	}
	c := color.NRGBAModel.Convert(decoded.At(5, 5)).(color.NRGBA)
	if c.R < 240 || c.G < 240 || c.B < 240 {
		t.Fatalf("expected white background in converted PNG, got RGB(%d,%d,%d)", c.R, c.G, c.B)
	}

	remaining, _ := mockStore.ListObjects(ctx, common.IncomingAttachmentsPrefix(compID))
	if len(remaining) != 0 {
		t.Fatalf("expected all incoming objects cleaned up, got %+v", remaining)
	}
}

func TestIngestIncomingAttachments_ConcurrentLargeImage(t *testing.T) {
	mockStore := newRaceIncomingStorage()
	mockStore.casBarrier = make(chan struct{})
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	compID := "555007"
	key := common.IncomingAttachmentsPrefix(compID) + "1766412346999_550e8400-e29b-41d4-a716-446655440099_shared.jpg"
	jpgRaw := encodeJPEGBytes(t, makeNoisyImage(2400, 1800, 29), 92)
	_, _ = mockStore.WriteRawObject(ctx, key, jpgRaw)

	fc1, _ := CreateFilesClient(ctx, compID)
	fc2, _ := CreateFilesClient(ctx, compID)

	var (
		wg             sync.WaitGroup
		count1, count2 int
		err1, err2     error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		count1, err1 = fc1.IngestIncomingAttachments(ctx, compID, []byte("pod-1"))
	}()
	go func() {
		defer wg.Done()
		count2, err2 = fc2.IngestIncomingAttachments(ctx, compID, []byte("pod-2"))
	}()
	wg.Wait()

	if err1 != nil || err2 != nil {
		t.Fatalf("expected no errors from concurrent pods, got err1=%v err2=%v", err1, err2)
	}
	if count1+count2 != 1 {
		t.Fatalf("expected exactly 1 pod to ingest optimized image, got count1=%d count2=%d", count1, count2)
	}
	verifyClient, _ := CreateFilesClient(ctx, compID)
	if len(verifyClient.GetFiles()) != 1 {
		t.Fatalf("expected exactly 1 catalog entry, got %d", len(verifyClient.GetFiles()))
	}
}
