package docstore

import (
	"context"
	"sync"
	"time"

	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

type Handler interface {
	ReadFromProto([]byte) error
}

// DocumentUpdateFunc is a callback function passed to Document.Update.
// It receives a cloned, type-safe representation of the document's protobuf message,
// modifies it in-place, and returns any validation or application-level errors.
type DocumentUpdateFunc func(proto.Message) error

type Document struct {
	Handler    Handler
	Storage    storage.StorageClient
	BucketName string
	ObjectName string
	Revision   string
	LastRead   time.Time
	Rwlock     sync.RWMutex
	ProtoMsg   proto.Message
}

func (d *Document) UpdateFromStorage() error {
	d.Rwlock.Lock()
	defer d.Rwlock.Unlock()

	return d.DoLoad()
}

func (d *Document) DoLoad() error {
	data, revision, err := d.Storage.ReadObject(context.Background(), d.BucketName, d.ObjectName)
	if err != nil {
		return err
	}

	err = d.Handler.ReadFromProto(data)
	if err != nil {
		return err
	}
	d.Revision = revision
	d.LastRead = time.Now()
	return nil
}

func (d *Document) Update(ctx context.Context, updateFn DocumentUpdateFunc) error {
	d.Rwlock.Lock()
	defer d.Rwlock.Unlock()

	for i := 0; i < 100; i++ {
		if err := d.DoLoad(); err != nil {
			return err
		}

		cloned := proto.Clone(d.ProtoMsg)
		if err := updateFn(cloned); err != nil {
			return err
		}

		newProtobuf, err := proto.Marshal(cloned)
		if err != nil {
			return err
		}

		_, err = d.Storage.WriteObjectIfRevisionMatch(ctx, d.BucketName, d.ObjectName, newProtobuf, d.Revision)
		if err != nil {
			if err == storage.RevisionWriteError {
				continue
			}

			return err
		}

		// Succeeded
		err = d.Handler.ReadFromProto(newProtobuf)
		if err != nil {
			return err
		}

		return nil
	}

	return storage.WriteFailedError
}
