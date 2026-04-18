package users

import (
	"context"
	"errors"
	"log/slog"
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
		client, err := storage.NewStorageClient()
		if err != nil {
			slog.Error("Failed to create storage client for users", "error", err)
		}
		users.Storage = client
		users.BucketName = storage.BucketName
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

type Role int32

const (
	RoleAdmin       Role = 0
	RoleContributor Role = 1
	RoleReader      Role = 2
	RoleEmployee    Role = 3
)

func (r Role) MayRead() bool {
	return r == RoleAdmin || r == RoleContributor || r == RoleReader
}

func (r Role) MayWrite() bool {
	return r == RoleAdmin || r == RoleContributor
}

func (r Role) MayDelete() bool {
	return r == RoleAdmin
}

func (r Role) MayAddUsers() bool {
	return r == RoleAdmin
}

func (r Role) MayExpense() bool {
	return r == RoleEmployee || r == RoleAdmin || r == RoleContributor
}

type CompanyRight struct {
	CompanyID string
	Role      Role
}

type User struct {
	ID    string
	Email string

	CompanyRights []CompanyRight
}

func (u *Users) GetUserByID(id string) *User {
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()
	for _, user := range u.users.Users {
		if user.Id == id {
			var rights []CompanyRight
			for compID, role := range user.CompanyRoles {
				rights = append(rights, CompanyRight{
					CompanyID: compID,
					Role:      Role(role),
				})
			}
			return &User{ID: user.Id, Email: user.Email, CompanyRights: rights}
		}
	}
	return nil
}

func (u *Users) GetUserByEmail(email string) *User {
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()
	for _, user := range u.users.Users {
		if user.Email == email {
			var rights []CompanyRight
			for compID, role := range user.CompanyRoles {
				rights = append(rights, CompanyRight{
					CompanyID: compID,
					Role:      Role(role),
				})
			}
			return &User{ID: user.Id, Email: user.Email, CompanyRights: rights}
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
				updatedUser := proto.Clone(user).(*UserProtoRow)
				updatedUser.Email = newEmail
				updatedUser.UpdatedAtUnixMs = time.Now().UnixMilli()
				newSlice[idx] = updatedUser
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
				updatedUser := proto.Clone(user).(*UserProtoRow)
				updatedUser.Id = newID
				updatedUser.UpdatedAtUnixMs = time.Now().UnixMilli()
				newSlice[idx] = updatedUser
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

func (u *Users) SetCompanyRole(userID string, companyID string, role Role) error {
	u.Rwlock.Lock()
	defer u.Rwlock.Unlock()

	for i := 0; i < 100; i++ {
		newSlice := append([]*UserProtoRow(nil), u.users.Users...)
		found := false
		for idx, user := range newSlice {
			if user.Id == userID {
				updatedUser := proto.Clone(user).(*UserProtoRow)
				if updatedUser.CompanyRoles == nil {
					updatedUser.CompanyRoles = make(map[string]UserProtoRow_Role)
				}
				updatedUser.CompanyRoles[companyID] = UserProtoRow_Role(role)
				updatedUser.UpdatedAtUnixMs = time.Now().UnixMilli()
				newSlice[idx] = updatedUser
				found = true
				break
			}
		}

		if !found {
			return errors.New("user not found")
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
	if err := proto.Unmarshal(data, &u.users); err != nil {
		return err
	}
	// Clear legacy fields from all users to prevent client-side decoding errors
	for _, user := range u.users.Users {
		user.ProtoReflect().SetUnknown(nil)
	}
	return nil
}
