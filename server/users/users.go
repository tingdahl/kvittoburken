package users

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"bokforing/audit"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/i18n"
	goutilsusers "github.com/tingdahl/goutils/users"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/docstore"

	"google.golang.org/protobuf/proto"
)

const SchemaMinor int32 = goutilsusers.SchemaMinor

// Type aliases from goutils/users
type UserProtoRow = goutilsusers.UserProtoRow
type UserSessionProfileProto = goutilsusers.UserSessionProfileProto
type UsersProto = goutilsusers.UsersProto

// Error aliases
var (
	ErrUserNotFound          = goutilsusers.ErrUserNotFound
	ErrUserAlreadyExists     = goutilsusers.ErrUserAlreadyExists
	ErrIdentityAlreadyLinked = goutilsusers.ErrIdentityAlreadyLinked
)

var (
	users UsersClient
)

func Init() {
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for users", "error", err)
	}
	users.Storage = client
	users.ObjectName = "users.v1.pb.zst"
	users.Client = &users
	users.SupportedSchemaMinor = SchemaMinor
	users.ProtoMsg = &users.users
	_ = users.UpdateFromStorage()
}

// CreateUsersClient initializes and returns the UsersClient.
func CreateUsersClient(ctx context.Context) (*UsersClient, error) {
	if err := users.UpdateFromStorage(); err != nil {
		return nil, err
	}
	return &users, nil
}

// GetUsersClient returns the global UsersClient instance.
func GetUsersClient() *UsersClient {
	return &users
}

type UsersClient struct {
	docstore.Document
	users UsersProto
}

func (u *UsersClient) GetSchemaMinorVersion() int32 {
	return u.users.SchemaMinorVersion
}

func (u *UsersClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	doc := msg.(*UsersProto)
	doc.SchemaMinorVersion = schemaMinor
	doc.LastModifiedByCommit = commit
}

func (u *UsersClient) GetDocument() *docstore.Document {
	return &u.Document
}

func (u *UsersClient) AddUser(email string, id string) error {
	return u.AddUserWithIdentity(email, id, "", "")
}

func (u *UsersClient) AddUserWithIdentity(email string, id string, providerID string, subjectID string) error {
	return u.Update(context.Background(), func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		identities := make(map[string]string)
		if providerID != "" && subjectID != "" {
			identities[providerID] = subjectID
		}
		usersProto.Users = append(usersProto.Users, &UserProtoRow{
			Id:              id,
			Email:           email,
			CreatedAtUnixMs: time.Now().UnixMilli(),
			UpdatedAtUnixMs: time.Now().UnixMilli(),
			Identities:      identities,
			TenantRoles:     make(map[int64]int32),
		})
		return nil
	})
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

func (r Role) MayAddExpenses() bool {
	return r == RoleEmployee || r == RoleAdmin || r == RoleContributor
}

func (r Role) String() string {
	switch r {
	case RoleAdmin:
		return "Admin"
	case RoleContributor:
		return "Contributor"
	case RoleReader:
		return "Reader"
	case RoleEmployee:
		return "Employee"
	default:
		return "Unknown"
	}
}

type CompanyRight struct {
	CompanyID int64
	Role      Role
}

type User struct {
	ID              string
	Email           string
	Name            string
	Issuer          string
	OIDCSub         string
	LocalSingleUser bool
	Identities      map[string]string
	CompanyRights   []CompanyRight
}

func (u *User) IsSiteAdmin() bool {
	for _, right := range u.CompanyRights {
		if right.CompanyID == common.SiteAdminCompanyID && right.Role == RoleAdmin {
			return true
		}
	}
	return false
}

func (u *User) MayReadCompany(companyID int64) bool {
	if u.LocalSingleUser {
		return true
	}
	for _, right := range u.CompanyRights {
		if right.CompanyID == companyID && right.Role.MayRead() {
			return true
		}
	}
	return false
}

func (u *User) MayWriteCompany(companyID int64) bool {
	if u.LocalSingleUser {
		return true
	}
	for _, right := range u.CompanyRights {
		if right.CompanyID == companyID && right.Role.MayWrite() {
			return true
		}
	}
	return false
}

func (u *User) MayAddUsers(companyID int64) bool {
	for _, right := range u.CompanyRights {
		if right.CompanyID == companyID && right.Role.MayAddUsers() {
			return true
		}
	}
	return false
}

func (u *User) MayDeleteCompany(companyID int64) bool {
	if u.LocalSingleUser {
		return true
	}
	for _, right := range u.CompanyRights {
		if right.CompanyID == companyID && right.Role.MayDelete() {
			return true
		}
		if right.CompanyID == common.SiteAdminCompanyID && right.Role == RoleAdmin {
			return true
		}
	}
	return false
}

func (u *User) MayAddUsersToCompany(companyID int64) bool {
	for _, right := range u.CompanyRights {
		if right.CompanyID == companyID && right.Role.MayAddUsers() {
			return true
		}
	}
	return false
}

func (u *User) MayAddExpensesToCompany(companyID int64) bool {
	if u.LocalSingleUser {
		return true
	}
	for _, right := range u.CompanyRights {
		if right.CompanyID == companyID && right.Role.MayAddExpenses() {
			return true
		}
	}
	return false
}

// GetUserProtoRowByID returns a deep copy of the UserProtoRow for the given ID.
func (u *UsersClient) GetUserProtoRowByID(id string) *UserProtoRow {
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()
	for _, user := range u.users.Users {
		if user.Id == id {
			return proto.Clone(user).(*UserProtoRow)
		}
	}
	return nil
}

// ListUsersForCompany returns copies of all UserProtoRow records that have a role in companyID.
func (u *UsersClient) ListUsersForCompany(companyID int64) []*UserProtoRow {
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()

	var result []*UserProtoRow
	for _, user := range u.users.Users {
		if user.TenantRoles == nil {
			continue
		}
		if _, ok := user.TenantRoles[companyID]; ok {
			result = append(result, proto.Clone(user).(*UserProtoRow))
		}
	}
	return result
}

// RemoveCompanyRole removes a user's role for the given company.
func (u *UsersClient) RemoveCompanyRole(ctx context.Context, userID string, companyID int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var targetUserEmail string
	err := u.Update(ctx, func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		for _, user := range usersProto.Users {
			if user.Id == userID {
				if user.TenantRoles != nil {
					delete(user.TenantRoles, companyID)
				}
				user.UpdatedAtUnixMs = time.Now().UnixMilli()
				targetUserEmail = user.Email
				return nil
			}
		}
		return errors.New("user not found")
	})
	if err != nil {
		return err
	}

	userDisplay := targetUserEmail
	if userDisplay == "" {
		userDisplay = userID
	}

	_ = audit.Log(ctx, strconv.FormatInt(companyID, 10), audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "USER_ROLE_REMOVED",
		HumanSummary: i18n.T(i18n.MsgAuditUserRoleRemoved, userDisplay),
		TechnicalDetails: map[string]string{
			"target_user_id":    userID,
			"target_user_email": targetUserEmail,
		},
	})

	return nil
}

func (u *UsersClient) GetUserByID(id string) *User {
	u.Rwlock.RLock()
	for _, user := range u.users.Users {
		if user.Id == id {
			rights := make([]CompanyRight, 0, len(user.TenantRoles))
			for compID, role := range user.TenantRoles {
				rights = append(rights, CompanyRight{
					CompanyID: compID,
					Role:      Role(role),
				})
			}
			identities := make(map[string]string)
			for k, v := range user.Identities {
				identities[k] = v
			}
			u.Rwlock.RUnlock()
			return &User{ID: user.Id, Email: user.Email, Name: user.Name, Identities: identities, CompanyRights: rights}
		}
	}
	u.Rwlock.RUnlock()

	// If not found in memory, reload from storage and check once more
	if err := u.UpdateFromStorage(); err == nil {
		u.Rwlock.RLock()
		defer u.Rwlock.RUnlock()
		for _, user := range u.users.Users {
			if user.Id == id {
				rights := make([]CompanyRight, 0, len(user.TenantRoles))
				for compID, role := range user.TenantRoles {
					rights = append(rights, CompanyRight{
						CompanyID: compID,
						Role:      Role(role),
					})
				}
				identities := make(map[string]string)
				for k, v := range user.Identities {
					identities[k] = v
				}
				return &User{ID: user.Id, Email: user.Email, Name: user.Name, Identities: identities, CompanyRights: rights}
			}
		}
	}

	return nil
}

func (u *UsersClient) GetUserByIdentity(providerID string, subjectID string) *User {
	if providerID == "" || subjectID == "" {
		return nil
	}
	u.Rwlock.RLock()
	for _, user := range u.users.Users {
		if (user.Identities != nil && user.Identities[providerID] == subjectID) || user.Id == subjectID {
			rights := make([]CompanyRight, 0, len(user.TenantRoles))
			for compID, role := range user.TenantRoles {
				rights = append(rights, CompanyRight{
					CompanyID: compID,
					Role:      Role(role),
				})
			}
			identities := make(map[string]string)
			for k, v := range user.Identities {
				identities[k] = v
			}
			u.Rwlock.RUnlock()
			return &User{ID: user.Id, Email: user.Email, Name: user.Name, Identities: identities, CompanyRights: rights}
		}
	}
	u.Rwlock.RUnlock()

	// Reload from storage fallback
	if err := u.UpdateFromStorage(); err == nil {
		u.Rwlock.RLock()
		defer u.Rwlock.RUnlock()
		for _, user := range u.users.Users {
			if (user.Identities != nil && user.Identities[providerID] == subjectID) || user.Id == subjectID {
				rights := make([]CompanyRight, 0, len(user.TenantRoles))
				for compID, role := range user.TenantRoles {
					rights = append(rights, CompanyRight{
						CompanyID: compID,
						Role:      Role(role),
					})
				}
				identities := make(map[string]string)
				for k, v := range user.Identities {
					identities[k] = v
				}
				return &User{ID: user.Id, Email: user.Email, Name: user.Name, Identities: identities, CompanyRights: rights}
			}
		}
	}

	return nil
}

func (u *UsersClient) LinkUserIdentity(userID string, providerID string, subjectID string) error {
	if providerID == "" || subjectID == "" {
		return errors.New("providerID and subjectID cannot be empty")
	}
	return u.Update(context.Background(), func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		for _, user := range usersProto.Users {
			if user.Id == userID || user.Email == userID {
				if user.Identities == nil {
					user.Identities = make(map[string]string)
				}
				user.Identities[providerID] = subjectID
				user.UpdatedAtUnixMs = time.Now().UnixMilli()
				return nil
			}
		}
		return errors.New("user not found to link identity")
	})
}

func (u *UsersClient) GetUserByEmail(email string) *User {
	u.Rwlock.RLock()
	for _, user := range u.users.Users {
		if strings.EqualFold(user.Email, email) {
			rights := make([]CompanyRight, 0, len(user.TenantRoles))
			for compID, role := range user.TenantRoles {
				rights = append(rights, CompanyRight{
					CompanyID: compID,
					Role:      Role(role),
				})
			}
			identities := make(map[string]string)
			for k, v := range user.Identities {
				identities[k] = v
			}
			u.Rwlock.RUnlock()
			return &User{ID: user.Id, Email: user.Email, Name: user.Name, Identities: identities, CompanyRights: rights}
		}
	}
	u.Rwlock.RUnlock()

	// If not found in memory, reload from storage and check once more
	if err := u.UpdateFromStorage(); err == nil {
		u.Rwlock.RLock()
		defer u.Rwlock.RUnlock()
		for _, user := range u.users.Users {
			if strings.EqualFold(user.Email, email) {
				rights := make([]CompanyRight, 0, len(user.TenantRoles))
				for compID, role := range user.TenantRoles {
					rights = append(rights, CompanyRight{
						CompanyID: compID,
						Role:      Role(role),
					})
				}
				identities := make(map[string]string)
				for k, v := range user.Identities {
					identities[k] = v
				}
				return &User{ID: user.Id, Email: user.Email, Name: user.Name, Identities: identities, CompanyRights: rights}
			}
		}
	}

	return nil
}

func (u *UsersClient) UpdateUserEmail(id string, newEmail string) error {
	return u.Update(context.Background(), func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		found := false
		for _, user := range usersProto.Users {
			if user.Id == id {
				user.Email = newEmail
				user.UpdatedAtUnixMs = time.Now().UnixMilli()
				found = true
				break
			}
		}
		if !found {
			return errors.New("user not found by ID")
		}
		return nil
	})
}

func (u *UsersClient) UpdateUserID(email string, newID string) error {
	return u.Update(context.Background(), func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		found := false
		for _, user := range usersProto.Users {
			if strings.EqualFold(user.Email, email) {
				user.Id = newID
				user.UpdatedAtUnixMs = time.Now().UnixMilli()
				found = true
				break
			}
		}
		if !found {
			return errors.New("user not found by Email")
		}
		return nil
	})
}

func (u *UsersClient) SetCompanyRole(ctx context.Context, userID string, companyID int64, role Role) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var targetUserEmail string
	err := u.Update(ctx, func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		for _, user := range usersProto.Users {
			if user.Id == userID {
				if user.TenantRoles == nil {
					user.TenantRoles = make(map[int64]int32)
				}
				user.TenantRoles[companyID] = int32(role)
				user.UpdatedAtUnixMs = time.Now().UnixMilli()
				targetUserEmail = user.Email
				return nil
			}
		}
		return errors.New("user not found")
	})
	if err != nil {
		return err
	}

	userDisplay := targetUserEmail
	if userDisplay == "" {
		userDisplay = userID
	}

	_ = audit.Log(ctx, strconv.FormatInt(companyID, 10), audit.AuditEntry{
		Module:       audit.ModuleCompany,
		Action:       "USER_ROLE_SET",
		HumanSummary: i18n.T(i18n.MsgAuditUserRoleSet, role.String(), userDisplay),
		TechnicalDetails: map[string]string{
			"target_user_id":    userID,
			"target_user_email": targetUserEmail,
			"role":              role.String(),
		},
	})

	return nil
}

func (u *UsersClient) ReadFromProto(data []byte) error {
	proto.Reset(&u.users)
	if data == nil {
		return nil
	}
	if err := proto.Unmarshal(data, &u.users); err != nil {
		return err
	}
	for _, user := range u.users.Users {
		user.ProtoReflect().SetUnknown(nil)
	}
	return nil
}

// RunMaintenance scans all users and removes permissions/roles for companies that no longer exist or are deleted.
func RunMaintenance(ctx context.Context) error {
	companyList, err := companies.ListCompanies(ctx, false)
	if err != nil {
		return fmt.Errorf("failed to list companies for users maintenance: %w", err)
	}

	validCompanies := make(map[int64]bool)
	for _, comp := range companyList {
		if comp.Id != 0 {
			validCompanies[comp.Id] = true
		}
	}

	u := GetUsersClient()
	if err := u.UpdateFromStorage(); err != nil {
		return fmt.Errorf("failed to load users from storage: %w", err)
	}

	var hasOrphanRoles bool
	for _, user := range u.users.Users {
		for compID := range user.TenantRoles {
			if !validCompanies[compID] {
				hasOrphanRoles = true
				break
			}
		}
		if hasOrphanRoles {
			break
		}
	}

	if !hasOrphanRoles {
		return nil
	}

	return u.Update(ctx, func(msg proto.Message) error {
		usersProto := msg.(*UsersProto)
		now := time.Now().UnixMilli()
		for _, user := range usersProto.Users {
			if user.TenantRoles == nil {
				continue
			}
			var removedAny bool
			for compID := range user.TenantRoles {
				if !validCompanies[compID] {
					delete(user.TenantRoles, compID)
					removedAny = true
					slog.InfoContext(ctx, "Maintenance: removed stale company role from user", "userId", user.Id, "companyId", compID)
				}
			}
			if removedAny {
				user.UpdatedAtUnixMs = now
			}
		}
		return nil
	})
}
