package protodb

import (
	"context"
	"sync"
	"time"

	"bokforing/storage"
)

type ProtoDB interface {
	ReadFromProto([]byte) error
}

// Class that can try to implement a change, and get a protobuf for the updated object
type DBBaseUpdater interface {
	GetUpdatedProtoBuf() ([]byte, error)
}

type DBBase struct {
	Handler    ProtoDB
	Storage    storage.StorageClient
	BucketName string
	ObjectName string
	Revision   string
	LastRead   time.Time
	Rwlock     sync.RWMutex
}

func (db *DBBase) UpdateFromStorage() error {
	db.Rwlock.Lock()
	defer db.Rwlock.Unlock()

	return db.DoLoad()
}

func (db *DBBase) DoLoad() error {
	data, revision, err := db.Storage.ReadObject(context.Background(), db.BucketName, db.ObjectName)
	if err != nil {
		return err
	}

	err = db.Handler.ReadFromProto(data)
	if err != nil {
		return err
	}
	db.Revision = revision
	db.LastRead = time.Now()
	return nil
}

func (db *DBBase) UpdateDatabase(ctx context.Context, updater DBBaseUpdater) error {
	db.Rwlock.Lock()
	defer db.Rwlock.Unlock()

	for i := 0; i < 100; i++ {
		if err := db.UpdateFromStorage(); err != nil {
			return err
		}

		newProtobuf, err := updater.GetUpdatedProtoBuf()
		if err != nil {
			return err
		}

		_, err = db.Storage.WriteObjectIfRevisionMatch(ctx, db.BucketName, db.ObjectName, newProtobuf, db.Revision)
		if err != nil {
			if err == storage.RevisionWriteError {
				continue
			}

			return err
		}

		//Succeeded
		err = db.Handler.ReadFromProto(newProtobuf)
		if err != nil {
			return err
		}

		return nil
	}

	return storage.WriteFailedError
}
