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
