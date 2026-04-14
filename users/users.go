package users

import (
	"context"
	"errors"
	"sync"
	"time"

	"bokforing/protodb"
	"bokforing/storage"
	"google.golang.org/protobuf/proto"
)

var GenerationWriteError = errors.New("Failed to write to storage. Please try again.")

var (
	users     Users
	usersOnce sync.Once
)

func GetUsers() *Users {
	usersOnce.Do(func() {
		users.Storage = storage.NewGoogleStorageClient()
		users.BucketName = "kvittoburken-prod"
		users.ObjectName = "users.pb"
		users.Handler = &users
		users.UpdateFromStorage()
	})

	return &users
}

type Users struct {
	protodb.DBBase
	users UsersProto
}


func (u *Users) AddUser(email string, id string) error {
	u.Rwlock.Lock()
	defer u.Rwlock.Unlock()

	for i := 0; i < 100; i++ {

		newSlice := append([]*UserProtoRow(nil), u.users.Users...)
		newSlice = append(newSlice, &UserProtoRow{
			Id:              id,
			Email:           email,
			CreatedAtUnixMs: time.Now().UnixMilli(),
			UpdatedAtUnixMs: time.Now().UnixMilli(),
		})

		usersclone := UsersProto{
			Users: newSlice,
		}

		data, err := proto.Marshal(&usersclone)
		if err != nil {
			return err
		}

		newGeneration, err := u.Storage.WriteObjectIfGenerationMatch(context.Background(), u.BucketName, u.ObjectName, data, u.Generation)
		if err != nil {
			if errors.Is(err, storage.GenerationError) || err == storage.GenerationError {
				if err := u.DoLoad(); err != nil {
					return err
				}
				continue
			}
			return err
		}

		u.Generation = newGeneration
		proto.Reset(&u.users)
		u.users.Users = newSlice
		return nil
	}

	return GenerationWriteError
}

type User struct {
	ID    string
	Email string
}

func (u *Users) GetUserByID(id string) *User {
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()
	for _, user := range u.users.Users {
		if user.Id == id {
			return &User{ID: user.Id, Email: user.Email}
		}
	}
	return nil
}

func (u *Users) GetUserByEmail(email string) *User {
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()
	for _, user := range u.users.Users {
		if user.Email == email {
			return &User{ID: user.Id, Email: user.Email}
		}
	}
	return nil
}

func (u *Users) UpdateUserEmail(id string, newEmail string) error {
	u.Rwlock.Lock()
	defer u.Rwlock.Unlock()

	for i := 0; i < 100; i++ {
		newSlice := append([]*UserProtoRow(nil), u.users.Users...)
		found := false
		for idx, user := range newSlice {
			if user.Id == id {
				updatedUser := *user
				updatedUser.Email = newEmail
				updatedUser.UpdatedAtUnixMs = time.Now().UnixMilli()
				newSlice[idx] = &updatedUser
				found = true
				break
			}
		}

		if !found {
			return errors.New("user not found by ID")
		}

		usersclone := UsersProto{Users: newSlice}
		data, err := proto.Marshal(&usersclone)
		if err != nil {
			return err
		}

		newGen, err := u.Storage.WriteObjectIfGenerationMatch(context.Background(), u.BucketName, u.ObjectName, data, u.Generation)
		if err != nil {
			if errors.Is(err, storage.GenerationError) {
				if err := u.DoLoad(); err != nil {
					return err
				}
				continue
			}
			return err
		}

		u.Generation = newGen
		proto.Reset(&u.users)
		u.users.Users = newSlice
		return nil
	}
	return GenerationWriteError
}

func (u *Users) UpdateUserID(email string, newID string) error {
	u.Rwlock.Lock()
	defer u.Rwlock.Unlock()

	for i := 0; i < 100; i++ {
		newSlice := append([]*UserProtoRow(nil), u.users.Users...)
		found := false
		for idx, user := range newSlice {
			if user.Email == email {
				updatedUser := *user
				updatedUser.Id = newID
				updatedUser.UpdatedAtUnixMs = time.Now().UnixMilli()
				newSlice[idx] = &updatedUser
				found = true
				break
			}
		}

		if !found {
			return errors.New("user not found by Email")
		}

		usersclone := UsersProto{Users: newSlice}
		data, err := proto.Marshal(&usersclone)
		if err != nil {
			return err
		}

		newGen, err := u.Storage.WriteObjectIfGenerationMatch(context.Background(), u.BucketName, u.ObjectName, data, u.Generation)
		if err != nil {
			if errors.Is(err, storage.GenerationError) {
				if err := u.DoLoad(); err != nil {
					return err
				}
				continue
			}
			return err
		}

		u.Generation = newGen
		proto.Reset(&u.users)
		u.users.Users = newSlice
		return nil
	}
	return GenerationWriteError
}

func (u *Users) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &u.users)
}
